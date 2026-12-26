//go:build linux && !android

package main

/*
#cgo linux pkg-config: gtk+-3.0 webkit2gtk-4.1
#include <gtk/gtk.h>
#include <webkit2/webkit2.h>
#include <stdlib.h>

static void on_window_destroy(GtkWidget *widget, gpointer data) {
    gtk_main_quit();
}

static gboolean on_decide_policy(WebKitWebView *web_view, WebKitPolicyDecision *decision, WebKitPolicyDecisionType type, gpointer user_data) {
    if (type == WEBKIT_POLICY_DECISION_TYPE_NEW_WINDOW_ACTION) {
        WebKitNavigationPolicyDecision *nav_decision = WEBKIT_NAVIGATION_POLICY_DECISION(decision);
        WebKitNavigationAction *action = webkit_navigation_policy_decision_get_navigation_action(nav_decision);
        WebKitURIRequest *request = webkit_navigation_action_get_request(action);
        const gchar *uri = webkit_uri_request_get_uri(request);
        if (uri != NULL && (g_str_has_prefix(uri, "https://") || g_str_has_prefix(uri, "http://"))) {
            gtk_show_uri_on_window(NULL, uri, GDK_CURRENT_TIME, NULL);
        }
        webkit_policy_decision_ignore(decision);
        return TRUE;
    }
    return FALSE;
}

static void set_gtk_dark_theme(int dark) {
    GtkSettings *settings = gtk_settings_get_default();
    if (settings != NULL) {
        g_object_set(settings, "gtk-application-prefer-dark-theme", dark ? TRUE : FALSE, NULL);
    }
}

static gboolean apply_dark_idle(gpointer data) {
    int dark = GPOINTER_TO_INT(data);
    set_gtk_dark_theme(dark);
    return FALSE;
}

static void schedule_gtk_dark_theme(int dark) {
    g_idle_add(apply_dark_idle, GINT_TO_POINTER(dark));
}

static void set_window_icon_png(GtkWindow *window, const unsigned char *buf, gsize len) {
    if (buf == NULL || len == 0) return;
    GdkPixbufLoader *loader = gdk_pixbuf_loader_new();
    if (gdk_pixbuf_loader_write(loader, buf, len, NULL)) {
        gdk_pixbuf_loader_close(loader, NULL);
        GdkPixbuf *pixbuf = gdk_pixbuf_loader_get_pixbuf(loader);
        if (pixbuf != NULL) {
            gtk_window_set_icon(window, pixbuf);
        }
    } else {
        gdk_pixbuf_loader_close(loader, NULL);
    }
    g_object_unref(loader);
}

static void run_gtk_webview(const char *url, int dark, const unsigned char *icon_buf, gsize icon_len) {
    gtk_init(0, NULL);
    set_gtk_dark_theme(dark);

    GtkWidget *window = gtk_window_new(GTK_WINDOW_TOPLEVEL);
    gtk_window_set_title(GTK_WINDOW(window), "BYOK Keychain");
    gtk_window_set_default_size(GTK_WINDOW(window), 1120, 740);
    gtk_window_set_position(GTK_WINDOW(window), GTK_WIN_POS_CENTER);

    GdkGeometry hints;
    hints.min_width = 760;
    hints.min_height = 520;
    gtk_window_set_geometry_hints(GTK_WINDOW(window), NULL, &hints, GDK_HINT_MIN_SIZE);

    set_window_icon_png(GTK_WINDOW(window), icon_buf, icon_len);
    g_signal_connect(window, "destroy", G_CALLBACK(on_window_destroy), NULL);

    GtkWidget *webview = webkit_web_view_new();
    WebKitSettings *wk_settings = webkit_web_view_get_settings(WEBKIT_WEB_VIEW(webview));
    webkit_settings_set_enable_write_console_messages_to_stdout(wk_settings, FALSE);

    g_signal_connect(webview, "decide-policy", G_CALLBACK(on_decide_policy), NULL);

    gtk_container_add(GTK_CONTAINER(window), webview);
    webkit_web_view_load_uri(WEBKIT_WEB_VIEW(webview), url);

    gtk_widget_show_all(window);
    gtk_widget_grab_focus(webview);
    gtk_main();
}
*/
import "C"
import "unsafe"

// runNativeWindow initializes a GTK3 + WebKit2GTK top-level window on Linux
// with embedded PNG window icon support and live dark/light headerbar switching.
func runNativeWindow(url, _ string, initialTheme string, iconPNG []byte, setThemeHook func(func(string))) error {
	setThemeHook(func(theme string) {
		dark := C.int(1)
		if theme == "light" {
			dark = 0
		}
		C.schedule_gtk_dark_theme(dark)
	})

	cURL := C.CString(url)
	defer C.free(unsafe.Pointer(cURL))

	dark := C.int(1)
	if initialTheme == "light" {
		dark = 0
	}

	var iconPtr *C.uchar
	var iconLen C.gsize
	if len(iconPNG) > 0 {
		iconPtr = (*C.uchar)(unsafe.Pointer(&iconPNG[0]))
		iconLen = C.gsize(len(iconPNG))
	}

	C.run_gtk_webview(cURL, dark, iconPtr, iconLen)
	return nil
}
