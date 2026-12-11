//go:build linux

package main

/*
#include <stdlib.h>

__attribute__((constructor)) static void setup_linux_env() {
    const char *display = getenv("DISPLAY");
    if (display != NULL && display[0] != '\0') {
        setenv("GDK_BACKEND", "x11", 1);
    }
    setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1", 1);
}
*/
import "C"
