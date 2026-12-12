//go:build linux

package main

/*
#include <stdlib.h>

__attribute__((constructor)) static void setup_linux_env() {
    const char *wayland = getenv("WAYLAND_DISPLAY");
    const char *display = getenv("DISPLAY");
    if (wayland != NULL && wayland[0] != '\0') {
        setenv("GDK_BACKEND", "wayland", 0);
    } else if (display != NULL && display[0] != '\0') {
        setenv("GDK_BACKEND", "x11", 0);
    }
    setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1", 0);
}
*/
import "C"
