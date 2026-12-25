// Startup-only instrumentation for a NEW, explicitly opted-in trace shell.
// No symbol interposition, injection into a running process, or TCP listener.
#include <QtCore/QCoreApplication>
#include <QtCore/QStringList>
#include <QtQml/qqmldebug.h>

#include <cstdlib>
#include <cstring>
#include <sys/stat.h>
#include <unistd.h>

namespace {
QString socketPath;

void startProfiler()
{
    if (std::strcmp(qVersion(), QT_VERSION_STR) != 0)
        qFatal("WhiteRose QML profiler Qt runtime mismatch");
    QQmlDebuggingEnabler::setServices({QStringLiteral("CanvasFrameRate"),
                                     QStringLiteral("EngineControl")});
    QQmlDebuggingEnabler::enableDebugging(true);
    if (!QQmlDebuggingEnabler::connectToLocalDebugger(
            socketPath, QQmlDebuggingEnabler::DoNotWaitForClient))
        qFatal("WhiteRose QML profiler local connector failed");
    qInfo("WR_QML_PROFILE_STARTUP unix profiler-only Qt=%s", QT_VERSION_STR);
}

struct Prepare {
    Prepare()
    {
        if (qEnvironmentVariable("WHITEROSE_SHELL_TRACE") != QLatin1String("1"))
            return;
        const auto run = qEnvironmentVariable("XDG_RUNTIME_DIR");
        socketPath = qEnvironmentVariable("WHITEROSE_QML_PROFILE_SOCKET");
        if (socketPath.isEmpty())
            return;
        // Remove BEFORE QuickShell snapshots its initial environment, so its
        // child programs cannot inherit the diagnostic library/connector.
        qunsetenv("LD_PRELOAD");
        qunsetenv("WHITEROSE_QML_PROFILE_SOCKET");
        struct stat directory {}, endpoint {};
        if (!run.startsWith(u'/') || socketPath != run + QLatin1String("/qml-profile")
            || lstat(run.toLocal8Bit().constData(), &directory) != 0
            || !S_ISDIR(directory.st_mode) || directory.st_uid != getuid()
            || (directory.st_mode & 0777) != 0700
            || lstat(socketPath.toLocal8Bit().constData(), &endpoint) != 0
            || !S_ISSOCK(endpoint.st_mode) || endpoint.st_uid != getuid())
            qFatal("WhiteRose QML profiler requires an owned private Unix socket");
        qAddPreRoutine(startProfiler);
    }
} prepare;
} // namespace
