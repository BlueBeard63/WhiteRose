// A bounded streaming client of Qt's profiler, not a general QML debugger.
// Output is WhiteRose JSONL, NOT Qt Creator's .qtd interchange format.
#include <QtCore/QCoreApplication>
#include <QtCore/QFile>
#include <QtCore/QJsonArray>
#include <QtCore/QJsonDocument>
#include <QtCore/QJsonObject>
#include <QtCore/QSocketNotifier>
#include <QtCore/QTimer>
#include <QtNetwork/QLocalSocket>
#include <private/qqmldebugconnection_p.h>
#include <private/qqmlprofilerclient_p.h>

#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <utility>
#include <sys/socket.h>
#include <sys/stat.h>
#include <unistd.h>

namespace {
constexpr int maxBytes = 1 << 20;
constexpr int maxTypes = 1024;
constexpr int maxEvents = 8192;
const QStringList services{QStringLiteral("CanvasFrameRate"), QStringLiteral("EngineControl")};
// No allocation sampling, debug messages, inspector or executable JS service.
constexpr quint64 bindingFeatures = (1ULL << ProfileBinding)
    | (1ULL << ProfileHandlingSignal) | (1ULL << ProfileSceneGraph);

class Receiver final : public QQmlProfilerEventReceiver {
public:
    QString runtime;
    QVector<QQmlProfilerEventType> types;
    int events = 0;
    int bytes = 0;
    QByteArray pending;
    qint64 peerPid = -1;
    bool stopped = false;
    bool recording = false;
    bool complete = false;

    [[noreturn]] void fail(const char *reason)
    {
        if (!pending.isEmpty())
            std::fwrite(pending.constData(), 1, pending.size(), stdout);
        std::fflush(stdout);
        std::fprintf(stderr, "WR_QML_PROFILE_FAILED %s\n", reason);
        std::fflush(stderr);
        std::_Exit(1);
    }

    void write(QJsonObject value)
    {
        const auto line = QJsonDocument(value).toJson(QJsonDocument::Compact) + '\n';
        if (bytes + line.size() > maxBytes)
            fail("output_limit");
        if (line.size() > 16384)
            fail("record_size_limit");
        if (pending.size() + line.size() > 16384)
            flush();
        bytes += line.size();
        pending += line;
    }

    void flush()
    {
        if (pending.isEmpty())
            return;
        const auto block = std::move(pending);
        pending.clear();
        if (std::fwrite(block.constData(), 1, block.size(), stdout) != size_t(block.size())
            || std::fflush(stdout) != 0)
            fail("output_io");
    }

    int numLoadedEventTypes() const override { return types.size(); }

    void addEventType(const QQmlProfilerEventType &type) override
    {
        if (types.size() >= maxTypes || type.location().filename().size() > 4096)
            fail("type_limit");
        const auto location = type.location();
        write({{"kind", "type"}, {"id", types.size()}, {"message", type.message()},
               {"range", type.rangeType()}, {"detail", type.detailType()},
               {"file", location.filename()}, {"line", location.line()}, {"column", location.column()}});
        types.append(type);
    }

    void addEvent(const QQmlProfilerEvent &event) override
    {
        if (events >= maxEvents)
            fail("event_limit");
        if (event.typeIndex() < 0 || event.typeIndex() >= types.size() || event.timestamp() < 0)
            fail("invalid_event");
        const auto &type = types[event.typeIndex()];
        const auto numbers = event.numbers<QVector<qint64>>();
        if (numbers.size() > 16)
            fail("event_data_limit");
        QJsonArray data;
        for (auto number : numbers)
            data.append(QString::number(number));
        write({{"kind", "event"}, {"type", event.typeIndex()},
               {"time_ns", QString::number(event.timestamp())}, {"data", data},
               {"range_stage", type.rangeType() < MaximumRangeType ? int(event.rangeStage()) : -1}});
        ++events;
    }
};
} // namespace

int main(int argc, char **argv)
{
    QCoreApplication app(argc, argv);
    if (app.arguments() == QStringList{app.arguments().first(), QStringLiteral("--version")}) {
        std::printf("{\"qt_build\":\"%s\",\"qt_runtime\":\"%s\",\"schema\":1}\n", QT_VERSION_STR, qVersion());
        return std::strcmp(qVersion(), QT_VERSION_STR) == 0 ? 0 : 1;
    }
    if (argc != 3 || std::strcmp(qVersion(), QT_VERSION_STR) != 0)
        return 2;
    const auto preset = QString::fromLocal8Bit(argv[2]);
    if (preset != QLatin1String("bindings") && preset != QLatin1String("javascript"))
        return 2;
    const quint64 features = bindingFeatures
        | (preset == QLatin1String("javascript") ? 1ULL << ProfileJavaScript : 0);
    Receiver receiver;
    receiver.runtime = QString::fromLocal8Bit(argv[1]);
    struct stat directory {};
    if (!receiver.runtime.startsWith(u'/')
        || lstat(argv[1], &directory) != 0 || !S_ISDIR(directory.st_mode)
        || directory.st_uid != getuid() || (directory.st_mode & 0777) != 0700)
        return 2;
    if (QFile::exists(receiver.runtime + QLatin1String("/qml-profile")))
        return 2;

    QQmlDebugConnection connection;
    QQmlProfilerClient client(&connection, &receiver, features);
    client.setRecording(false);
    // Do not alter Qt's flush interval or allocation sampling policy.
    QObject::connect(&connection, &QQmlDebugConnection::connected, &app, [&] {
        // Qt exposes service versions after the handshake. The startup helper
        // also uses a positive two-service allowlist, not this negative check.
        for (const auto &name : services) {
            if (connection.serviceVersion(name) < 0)
                receiver.fail("missing_profiler_service");
        }
        for (const auto *name : {"V8Debugger", "QmlDebugger", "QmlInspector", "QmlPreview",
                                 "DebugMessages", "NativeQmlDebugger"}) {
            if (connection.serviceVersion(QLatin1String(name)) >= 0)
                receiver.fail("unexpected_debug_service");
        }
        const auto sockets = connection.findChildren<QLocalSocket *>();
        if (sockets.size() != 1)
            receiver.fail("local_socket_identity");
        struct ucred peer {};
        socklen_t size = sizeof(peer);
        if (getsockopt(sockets.first()->socketDescriptor(), SOL_SOCKET, SO_PEERCRED, &peer, &size) != 0
            || size != sizeof(peer) || peer.uid != getuid())
            receiver.fail("peer_identity");
        receiver.peerPid = peer.pid;
        receiver.write({{"kind", "connected"}, {"peer_pid", receiver.peerPid},
                        {"qt", qVersion()}, {"services", QJsonArray::fromStringList(services)},
                        {"features", QString::number(features)}, {"preset", preset}, {"transport", "unix"}});
        receiver.flush();
    });
    QObject::connect(&connection, &QQmlDebugConnection::disconnected, &app, [&] {
        if (!receiver.complete)
            receiver.fail("early_disconnect");
    });
    QObject::connect(&client, &QQmlProfilerClient::traceStarted, &app, [&](qint64 timestamp, const QList<int> &) {
        receiver.write({{"kind", "trace_started"}, {"time_ns", QString::number(timestamp)}});
        receiver.flush();
    });
    QObject::connect(&client, &QQmlProfilerClient::complete, &app, [&](qint64 timestamp) {
        if (!receiver.stopped || receiver.complete || receiver.events == 0)
            receiver.fail("unexpected_or_empty_completion");
        receiver.complete = true;
        receiver.write({{"kind", "complete"}, {"time_ns", QString::number(timestamp)},
                        {"events", receiver.events}, {"types", receiver.types.size()}});
        receiver.flush();
        // Stay alive until the controller's ordinary owned cleanup. This
        // preserves the distinction between expected stop and early exit.
    });

    QSocketNotifier control(STDIN_FILENO, QSocketNotifier::Read);
    QObject::connect(&control, &QSocketNotifier::activated, &app, [&] {
        unsigned char command;
        if (read(STDIN_FILENO, &command, 1) != 1)
            receiver.fail("control_closed");
        if (command == 1 && !receiver.recording) {
            if (receiver.peerPid <= 0 || client.state() != QQmlDebugClient::Enabled)
                receiver.fail("start_before_connection");
            receiver.recording = true;
            client.setRecording(true);
        } else if (command == 0 && receiver.recording && !receiver.stopped) {
            receiver.stopped = true;
            client.setRecording(false);
        } else {
            receiver.fail("invalid_control_sequence");
        }
    });
    // Batch only observer output. Do not alter Qt's producer flush interval,
    // allocation sampling, event contents or the existing read-record limit.
    QTimer outputFlush;
    QObject::connect(&outputFlush, &QTimer::timeout, &app, [&] { receiver.flush(); });
    outputFlush.start(25);
    QTimer::singleShot(25000, &app, [&] { receiver.fail("collector_deadline"); });
    connection.startLocalServer(receiver.runtime + QLatin1String("/qml-profile"));
    return app.exec();
}
