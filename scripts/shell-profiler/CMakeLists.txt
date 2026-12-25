cmake_minimum_required(VERSION 3.22)
project(WhiteRoseShellProfiler LANGUAGES CXX)

# Deliberately separate from application/package builds. This uses Qt private
# client APIs and must be rebuilt against the shell's exact Qt runtime.
find_package(Qt6 6.4 REQUIRED COMPONENTS Core Network Qml QmlDebugPrivate)
set(CMAKE_CXX_STANDARD 17)
set(CMAKE_CXX_STANDARD_REQUIRED ON)

add_library(wr-qml-profile-startup SHARED startup.cpp)
target_link_libraries(wr-qml-profile-startup PRIVATE Qt6::Core Qt6::Qml)
add_executable(wr-qml-profile-collector collector.cpp)
target_link_libraries(wr-qml-profile-collector PRIVATE Qt6::Core Qt6::Network Qt6::QmlDebugPrivate)
foreach(target wr-qml-profile-startup wr-qml-profile-collector)
    target_compile_options(${target} PRIVATE -Wall -Wextra -Werror)
endforeach()
