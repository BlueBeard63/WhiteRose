// Opt-in snapshots in a NEW private Office process, never a running app.
// No symbol interposition, stack collection, allocator tuning or reclamation.
#define _GNU_SOURCE
#include <errno.h>
#include <gnu/libc-version.h>
#include <inttypes.h>
#include <malloc.h>
#include <poll.h>
#include <pthread.h>
#include <stddef.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/time.h>
#include <sys/un.h>
#include <time.h>
#include <unistd.h>

#define XML_LIMIT 65536
static int listener = -1;
static int channel = -1;
static pid_t controller_pid;
struct buffer {
    char xml[XML_LIMIT];
    size_t used;
};
static struct buffer output;

static ssize_t collect(void *cookie, const char *data, size_t size)
{
    struct buffer *value = cookie;
    if (size > sizeof(value->xml) - value->used) {
        errno = EFBIG;
        return -1;
    }
    memcpy(value->xml + value->used, data, size);
    value->used += size;
    return (ssize_t)size;
}

static int transmit(const char *data, size_t size)
{
    while (size) {
        ssize_t sent = send(channel, data, size, MSG_NOSIGNAL);
        if (sent <= 0)
            return -1;
        data += sent;
        size -= (size_t)sent;
    }
    return 0;
}

static uint64_t now_ns(void)
{
    struct timespec value;
    if (clock_gettime(CLOCK_MONOTONIC, &value))
        return 0;
    return (uint64_t)value.tv_sec * UINT64_C(1000000000) + (uint64_t)value.tv_nsec;
}

static void failed_sample(unsigned code)
{
    char message[64];
    int size = snprintf(message, sizeof(message), "{\"schema\":1,\"error\":%u}\n", code);
    if (size > 0 && (size_t)size < sizeof(message))
        (void)transmit(message, (size_t)size);
}

static void *observe(void *unused)
{
    (void)unused;
    // Each startup process has its OWN endpoint. The controller connects once,
    // only after UNO readiness and containment identify the measured server.
    // Never accept a second client, including after a credential failure.
    struct pollfd pending = {.fd = listener, .events = POLLIN};
    int ready = poll(&pending, 1, 25000); // Existing parent Office readiness ceiling.
    if (ready == 1 && (pending.revents & POLLIN))
        channel = accept4(listener, NULL, NULL, SOCK_CLOEXEC);
    close(listener);
    listener = -1;
    if (channel < 0)
        return NULL;
    struct timeval send_limit = {.tv_sec = 2}, idle_limit = {.tv_sec = 600};
    struct ucred peer;
    socklen_t peer_size = sizeof(peer);
    if (getsockopt(channel, SOL_SOCKET, SO_PEERCRED, &peer, &peer_size)
        || peer.pid != controller_pid || peer.uid != getuid()
        || setsockopt(channel, SOL_SOCKET, SO_SNDTIMEO, &send_limit, sizeof(send_limit))
        || setsockopt(channel, SOL_SOCKET, SO_RCVTIMEO, &idle_limit, sizeof(idle_limit)))
        goto done;
    // Allocate the observer's stream once, before the first snapshot.
    // Pass the buffer as the cookie rather than modifying unescaped globals:
    // glibc marks malloc_info leaf, although its FILE can call our writer.
    FILE *stream = fopencookie(&output, "w", (cookie_io_functions_t){.write = collect});
    if (!stream) {
        failed_sample(1);
        goto done;
    }
    if (setvbuf(stream, NULL, _IONBF, 0)) {
        failed_sample(2);
        goto finish;
    }
    for (unsigned char index = 1; index <= 4; ++index) {
        unsigned char request;
        ssize_t count;
        do {
            count = recv(channel, &request, 1, 0);
        } while (count < 0 && errno == EINTR);
        if (count != 1 || request != index) {
            failed_sample(3);
            goto finish;
        }
        output.used = 0;
        uint64_t began = now_ns();
        int status = malloc_info(0, stream);
        uint64_t ended = now_ns();
        if (status || ferror(stream) || !output.used || !began || ended < began) {
            failed_sample(status ? 4 : (ferror(stream) ? 5 : 6));
            goto finish;
        }
        char header[256];
        int size = snprintf(header, sizeof(header),
            "{\"schema\":1,\"checkpoint\":%u,\"started_ns\":%" PRIu64
            ",\"finished_ns\":%" PRIu64 ",\"bytes\":%zu,\"libc\":\"%s\"}\n",
            index, began, ended, output.used, gnu_get_libc_version());
        if (size <= 0 || (size_t)size >= sizeof(header)
            || transmit(header, (size_t)size) || transmit(output.xml, output.used))
            goto finish;
    }
    // Keep observer resources stable until the parent closes, not just until
    // the final sample. No fifth sample or arbitrary command is supported.
    unsigned char ignored;
    (void)recv(channel, &ignored, 1, 0);
finish:
    fclose(stream);
done:
    close(channel);
    return NULL;
}

__attribute__((constructor)) static void prepare(void)
{
    const char *target = getenv("WHITEROSE_OFFICE_ALLOCATOR_EXE");
    const char *endpoint = getenv("WHITEROSE_OFFICE_ALLOCATOR_SOCKET_PREFIX");
    const char *controller = getenv("WHITEROSE_OFFICE_ALLOCATOR_PARENT");
    struct stat own, expected;
    if (!target || !endpoint || !controller || getuid() != geteuid()
        || stat("/proc/self/exe", &own) || stat(target, &expected)
        || own.st_dev != expected.st_dev || own.st_ino != expected.st_ino)
        return; // Shell/oosplash and every non-target executable stay inactive.
    struct sockaddr_un address = {.sun_family = AF_UNIX};
    char *end;
    long parent = strtol(controller, &end, 10);
    if (!*endpoint || parent <= 0 || *end || (pid_t)parent != parent)
        return;
    controller_pid = (pid_t)parent;
    int length = snprintf(address.sun_path + 1, sizeof(address.sun_path) - 1,
                          "%s-%ld", endpoint, (long)getpid());
    if (length <= 0 || (size_t)length >= sizeof(address.sun_path) - 1)
        return;
    unsetenv("LD_PRELOAD");
    unsetenv("WHITEROSE_OFFICE_ALLOCATOR_EXE");
    unsetenv("WHITEROSE_OFFICE_ALLOCATOR_SOCKET_PREFIX");
    unsetenv("WHITEROSE_OFFICE_ALLOCATOR_PARENT");
    listener = socket(AF_UNIX, SOCK_STREAM | SOCK_CLOEXEC, 0);
    if (listener < 0)
        return;
    if (bind(listener, (struct sockaddr *)&address,
             (socklen_t)(offsetof(struct sockaddr_un, sun_path) + 1 + (size_t)length))
        || listen(listener, 1))
        goto failed;
    pthread_attr_t attr;
    if (pthread_attr_init(&attr))
        goto failed;
    pthread_t thread;
    int error = pthread_attr_setdetachstate(&attr, PTHREAD_CREATE_DETACHED);
    if (!error)
        error = pthread_attr_setstacksize(&attr, 128 * 1024);
    if (!error)
        error = pthread_create(&thread, &attr, observe, NULL);
    pthread_attr_destroy(&attr);
    if (!error)
        return;
failed:
    close(listener);
    listener = -1;
}
