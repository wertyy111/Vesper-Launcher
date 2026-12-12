//go:build linux

package main

/*
#cgo pkg-config: gtk+-3.0 wayland-client gdk-wayland-3.0
#cgo LDFLAGS: -lm
#include <gtk/gtk.h>
#include <gdk/gdkwayland.h>
#include <math.h>
#include <stdlib.h>
#include <string.h>
#include "ext_background_effect_v1_client.h"

typedef struct { double x, y, w, h, r; } vesper_shape_rect;
typedef struct { int n; vesper_shape_rect *rects; } vesper_shape_job;

static struct wl_compositor *g_wl_compositor = NULL;
static struct ext_background_effect_manager_v1 *g_bg_effect_mgr = NULL;
static struct ext_background_effect_surface_v1 *g_bg_effect_surf = NULL;
static struct wl_surface *g_bound_wl_surface = NULL;
static int g_wl_registry_inited = 0;
static vesper_shape_rect g_last_rects[64];
static int g_last_n = 0;

static void vesper_set_app_identity(void) {
    g_set_prgname("VesperLauncher");
}

static void vesper_bg_capabilities(void *data, struct ext_background_effect_manager_v1 *mgr, uint32_t flags) {
    (void)data;
    (void)mgr;
    (void)flags;
}

static const struct ext_background_effect_manager_v1_listener g_bg_effect_listener = {
    .capabilities = vesper_bg_capabilities,
};

static void vesper_registry_global(void *data, struct wl_registry *reg, uint32_t name, const char *iface, uint32_t version) {
    (void)data;
    if (strcmp(iface, "wl_compositor") == 0) {
        g_wl_compositor = wl_registry_bind(reg, name, &wl_compositor_interface, version < 4 ? version : 4);
    } else if (strcmp(iface, "ext_background_effect_manager_v1") == 0) {
        g_bg_effect_mgr = wl_registry_bind(reg, name, &ext_background_effect_manager_v1_interface, 1);
        if (g_bg_effect_mgr != NULL) {
            ext_background_effect_manager_v1_add_listener(g_bg_effect_mgr, &g_bg_effect_listener, NULL);
        }
    }
}

static void vesper_registry_remove(void *data, struct wl_registry *reg, uint32_t name) {
    (void)data;
    (void)reg;
    (void)name;
}

static const struct wl_registry_listener g_registry_listener = {
    .global = vesper_registry_global,
    .global_remove = vesper_registry_remove,
};

static void vesper_ensure_wayland_globals(GdkDisplay *display) {
    if (g_wl_registry_inited || !GDK_IS_WAYLAND_DISPLAY(display)) {
        return;
    }
    g_wl_registry_inited = 1;
    struct wl_display *wl_dpy = gdk_wayland_display_get_wl_display(display);
    if (wl_dpy == NULL) {
        return;
    }
    struct wl_registry *reg = wl_display_get_registry(wl_dpy);
    if (reg == NULL) {
        return;
    }
    wl_registry_add_listener(reg, &g_registry_listener, NULL);
    wl_display_roundtrip(wl_dpy);
    wl_registry_destroy(reg);
}

static void vesper_wl_region_add_rounded_rect(struct wl_region *region, const vesper_shape_rect *rect) {
    int x = (int)llround(rect->x);
    int y = (int)llround(rect->y);
    int w = (int)llround(rect->w);
    int h = (int)llround(rect->h);
    if (w <= 0 || h <= 0) return;

    double r = rect->r;
    double maxR = (w < h ? w : h) / 2.0;
    if (r > maxR) r = maxR;
    if (r <= 1.0) {
        wl_region_add(region, x, y, w, h);
        return;
    }

    int ir = (int)floor(r);
    int midH = h - 2 * ir;
    if (midH > 0) {
        wl_region_add(region, x, y + ir, w, midH);
    }
    for (int dy = 0; dy < ir; dy += 2) {
        int bandH = (dy + 2 <= ir) ? 2 : (ir - dy);
        double distFromCenter = r - (dy + bandH * 0.5);
        double chord = sqrt(fmax(0.0, r * r - distFromCenter * distFromCenter));
        int inset = (int)ceil(r - chord);
        int bandW = w - 2 * inset;
        if (bandW > 0) {
            wl_region_add(region, x + inset, y + dy, bandW, bandH);
            wl_region_add(region, x + inset, y + h - dy - bandH, bandW, bandH);
        }
    }
}

static void vesper_apply_wayland_blur(GtkWidget *win, int n, vesper_shape_rect *rects) {
    GdkWindow *gdk_win = gtk_widget_get_window(win);
    if (gdk_win == NULL) return;
    GdkDisplay *display = gdk_window_get_display(gdk_win);
    if (!GDK_IS_WAYLAND_DISPLAY(display)) return;

    vesper_ensure_wayland_globals(display);
    if (g_bg_effect_mgr == NULL || g_wl_compositor == NULL) return;

    struct wl_surface *wl_surf = gdk_wayland_window_get_wl_surface(gdk_win);
    if (wl_surf == NULL) return;

    if (g_bound_wl_surface != wl_surf) {
        if (g_bg_effect_surf != NULL) {
            ext_background_effect_surface_v1_destroy(g_bg_effect_surf);
            g_bg_effect_surf = NULL;
        }
        g_bg_effect_surf = ext_background_effect_manager_v1_get_background_effect(g_bg_effect_mgr, wl_surf);
        g_bound_wl_surface = wl_surf;
    }
    if (g_bg_effect_surf == NULL) return;

    if (n <= 0) {
        ext_background_effect_surface_v1_set_blur_region(g_bg_effect_surf, NULL);
    } else {
        struct wl_region *region = wl_compositor_create_region(g_wl_compositor);
        for (int i = 0; i < n; i++) {
            vesper_wl_region_add_rounded_rect(region, &rects[i]);
        }
        ext_background_effect_surface_v1_set_blur_region(g_bg_effect_surf, region);
        wl_region_destroy(region);
    }
    wl_surface_commit(wl_surf);
}

static GtkWidget *vesper_find_main_window(void) {
    GList *list = gtk_window_list_toplevels();
    GtkWidget *found = NULL;
    for (GList *it = list; it != NULL; it = it->next) {
        GtkWindow *w = GTK_WINDOW(it->data);
        if (gtk_window_get_window_type(w) == GTK_WINDOW_TOPLEVEL && gtk_widget_get_visible(GTK_WIDGET(w))) {
            found = GTK_WIDGET(w);
            break;
        }
    }
    g_list_free(list);
    return found;
}

static void vesper_rounded_rect(cairo_t *cr, double x, double y, double w, double h, double r) {
    double maxR = (w < h ? w : h) / 2.0;
    if (r > maxR) r = maxR;
    if (r < 0) r = 0;
    cairo_new_sub_path(cr);
    cairo_arc(cr, x + w - r, y + r, r, -G_PI / 2, 0);
    cairo_arc(cr, x + w - r, y + h - r, r, 0, G_PI / 2);
    cairo_arc(cr, x + r, y + h - r, r, G_PI / 2, G_PI);
    cairo_arc(cr, x + r, y + r, r, G_PI, 3 * G_PI / 2);
    cairo_close_path(cr);
}

static gboolean vesper_on_map_event(GtkWidget *win, GdkEvent *event, gpointer data) {
    (void)event;
    (void)data;
    if (g_last_n > 0) {
        vesper_apply_wayland_blur(win, g_last_n, g_last_rects);
    }
    return FALSE;
}

static void vesper_strip_gtk_window_chrome(GtkWidget *win) {
    gtk_window_set_decorated(GTK_WINDOW(win), FALSE);
    GtkCssProvider *provider = gtk_css_provider_new();
    const char *css =
        "window, window.background, decoration, .csd, .ssd, .solid-csd {"
        "  border: none;"
        "  outline: none;"
        "  box-shadow: none;"
        "  border-radius: 0;"
        "  margin: 0;"
        "  padding: 0;"
        "  background-color: transparent;"
        "}";
    gtk_css_provider_load_from_data(provider, css, -1, NULL);
    GdkScreen *screen = gtk_widget_get_screen(win);
    if (screen != NULL) {
        gtk_style_context_add_provider_for_screen(
            screen,
            GTK_STYLE_PROVIDER(provider),
            GTK_STYLE_PROVIDER_PRIORITY_USER
        );
    }
    g_object_unref(provider);
}

static gboolean vesper_apply_shape_idle(gpointer data) {
    vesper_shape_job *job = (vesper_shape_job *)data;
    g_last_n = job->n > 64 ? 64 : job->n;
    if (g_last_n > 0 && job->rects != NULL) {
        memcpy(g_last_rects, job->rects, sizeof(vesper_shape_rect) * g_last_n);
    }
    GtkWidget *win = vesper_find_main_window();
    if (win != NULL && gtk_widget_get_realized(win)) {
        if (g_object_get_data(G_OBJECT(win), "vesper-map-hooked") == NULL) {
            vesper_strip_gtk_window_chrome(win);
            g_signal_connect(win, "map-event", G_CALLBACK(vesper_on_map_event), NULL);
            g_object_set_data(G_OBJECT(win), "vesper-map-hooked", GINT_TO_POINTER(1));
        }
        GdkWindow *gdk_win = gtk_widget_get_window(win);
        GdkDisplay *display = gdk_win ? gdk_window_get_display(gdk_win) : NULL;
        if (display != NULL && GDK_IS_WAYLAND_DISPLAY(display)) {
            vesper_apply_wayland_blur(win, job->n, job->rects);
        } else {
            int width = gtk_widget_get_allocated_width(win);
            int height = gtk_widget_get_allocated_height(win);
            if (job->n <= 0 || width <= 0 || height <= 0) {
                gtk_widget_shape_combine_region(win, NULL);
            } else {
                cairo_surface_t *mask = cairo_image_surface_create(CAIRO_FORMAT_ARGB32, width, height);
                cairo_t *cr = cairo_create(mask);
                cairo_set_antialias(cr, CAIRO_ANTIALIAS_NONE);
                cairo_set_source_rgba(cr, 1, 1, 1, 1);
                for (int i = 0; i < job->n; i++) {
                    vesper_shape_rect *r = &job->rects[i];
                    vesper_rounded_rect(cr, r->x, r->y, r->w, r->h, r->r);
                    cairo_fill(cr);
                }
                cairo_destroy(cr);
                cairo_surface_flush(mask);
                cairo_region_t *region = gdk_cairo_region_create_from_surface(mask);
                gtk_widget_shape_combine_region(win, region);
                cairo_region_destroy(region);
                cairo_surface_destroy(mask);
            }
        }
        gtk_widget_queue_draw(win);
    }
    free(job->rects);
    free(job);
    return G_SOURCE_REMOVE;
}

static void vesper_schedule_shape(int n, vesper_shape_rect *rects) {
    vesper_shape_job *job = (vesper_shape_job *)malloc(sizeof(vesper_shape_job));
    job->n = n;
    job->rects = NULL;
    if (n > 0) {
        job->rects = (vesper_shape_rect *)malloc(sizeof(vesper_shape_rect) * n);
        memcpy(job->rects, rects, sizeof(vesper_shape_rect) * n);
    }
    g_idle_add(vesper_apply_shape_idle, job);
}
*/
import "C"

import "unsafe"

func init() {
	C.vesper_set_app_identity()
}

func applyWindowShape(rects []ShapeRect) {
	n := len(rects)
	if n > 64 {
		n = 64
	}
	var ptr *C.vesper_shape_rect
	if n > 0 {
		buf := C.malloc(C.size_t(n) * C.size_t(unsafe.Sizeof(C.vesper_shape_rect{})))
		defer C.free(buf)
		arr := unsafe.Slice((*C.vesper_shape_rect)(buf), n)
		for i := 0; i < n; i++ {
			arr[i] = C.vesper_shape_rect{
				x: C.double(rects[i].X),
				y: C.double(rects[i].Y),
				w: C.double(rects[i].W),
				h: C.double(rects[i].H),
				r: C.double(rects[i].R),
			}
		}
		ptr = (*C.vesper_shape_rect)(buf)
	}
	C.vesper_schedule_shape(C.int(n), ptr)
}
