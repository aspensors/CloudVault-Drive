//go:build linux && gui

package main

/*
#cgo linux pkg-config: gtk+-3.0 webkit2gtk-4.1

#include <gtk/gtk.h>
#include <gdk-pixbuf/gdk-pixbuf.h>
#include <webkit2/webkit2.h>
#include <stdlib.h>
#include <string.h>

extern void goCVOpenExternal(char* uri);

static GtkWidget* cv_window = NULL;
static char* cv_allowed_origin = NULL;

static gboolean cv_is_allowed_uri(const char* uri) {
	if (!uri || uri[0] == '\0') {
		return TRUE;
	}
	if (strcmp(uri, "about:blank") == 0) {
		return TRUE;
	}
	if (!cv_allowed_origin) {
		return FALSE;
	}
	size_t n = strlen(cv_allowed_origin);
	if (strncmp(uri, cv_allowed_origin, n) != 0) {
		return FALSE;
	}
	char next = uri[n];
	return (next == '\0' || next == '/' || next == '?' || next == '#');
}

static gboolean cv_decide_policy(WebKitWebView* web_view, WebKitPolicyDecision* decision, WebKitPolicyDecisionType type, gpointer user_data) {
	(void)web_view;
	(void)user_data;
	if (type == WEBKIT_POLICY_DECISION_TYPE_NAVIGATION_ACTION || type == WEBKIT_POLICY_DECISION_TYPE_NEW_WINDOW_ACTION) {
		WebKitNavigationPolicyDecision* nav = WEBKIT_NAVIGATION_POLICY_DECISION(decision);
		WebKitNavigationAction* action = webkit_navigation_policy_decision_get_navigation_action(nav);
		if (action) {
			WebKitURIRequest* req = webkit_navigation_action_get_request(action);
			if (req) {
				const char* uri = webkit_uri_request_get_uri(req);
				if (uri && !cv_is_allowed_uri(uri)) {
					webkit_policy_decision_ignore(decision);
					goCVOpenExternal((char*)uri);
					return TRUE;
				}
				if (uri && type == WEBKIT_POLICY_DECISION_TYPE_NEW_WINDOW_ACTION) {
					webkit_policy_decision_ignore(decision);
					webkit_web_view_load_uri(web_view, uri);
					return TRUE;
				}
			}
		}
	}
	return FALSE;
}

static void cv_on_destroy(GtkWidget* widget, gpointer user_data) {
	(void)widget;
	(void)user_data;
	cv_window = NULL;
	gtk_main_quit();
}

static gboolean cv_present_window(gpointer user_data) {
	(void)user_data;
	if (cv_window && GTK_IS_WINDOW(cv_window)) {
		gtk_widget_show_all(cv_window);
		gtk_window_deiconify(GTK_WINDOW(cv_window));
		gtk_window_present_with_time(GTK_WINDOW(cv_window), GDK_CURRENT_TIME);
	}
	return G_SOURCE_REMOVE;
}

static gboolean cv_quit_main(gpointer user_data) {
	(void)user_data;
	gtk_main_quit();
	return G_SOURCE_REMOVE;
}

static void cv_schedule_show(void) {
	g_idle_add(cv_present_window, NULL);
}

static void cv_schedule_quit(void) {
	g_idle_add(cv_quit_main, NULL);
}

static int cv_run_window(const char* url, const char* allowed_origin, const unsigned char* icon_data, int icon_len, int start_hidden) {
	int argc = 0;
	char** argv = NULL;

	g_set_prgname("cloudvault-drive");
	g_set_application_name("CloudVault Drive");

	if (!gtk_init_check(&argc, &argv)) {
		return -1;
	}

	if (cv_allowed_origin) {
		free(cv_allowed_origin);
	}
	cv_allowed_origin = allowed_origin ? strdup(allowed_origin) : NULL;

	GtkWidget* win = gtk_window_new(GTK_WINDOW_TOPLEVEL);
	cv_window = win;
	gtk_window_set_title(GTK_WINDOW(win), "CloudVault Drive");
	gtk_window_set_role(GTK_WINDOW(win), "cloudvault-drive");
	gtk_window_set_default_size(GTK_WINDOW(win), 1120, 760);

	GdkGeometry hints;
	memset(&hints, 0, sizeof(hints));
	hints.min_width = 880;
	hints.min_height = 580;
	gtk_window_set_geometry_hints(GTK_WINDOW(win), NULL, &hints, GDK_HINT_MIN_SIZE);

	if (icon_data && icon_len > 0) {
		GdkPixbufLoader* loader = gdk_pixbuf_loader_new();
		if (loader) {
			if (gdk_pixbuf_loader_write(loader, icon_data, (gsize)icon_len, NULL) &&
				gdk_pixbuf_loader_close(loader, NULL)) {
				GdkPixbuf* pb = gdk_pixbuf_loader_get_pixbuf(loader);
				if (pb) {
					gtk_window_set_icon(GTK_WINDOW(win), pb);
				}
			}
			g_object_unref(loader);
		}
	}

	WebKitWebView* webview = WEBKIT_WEB_VIEW(webkit_web_view_new());
	WebKitSettings* settings = webkit_web_view_get_settings(webview);
	if (settings) {
		webkit_settings_set_enable_developer_extras(settings, FALSE);
		webkit_settings_set_enable_write_console_messages_to_stdout(settings, FALSE);
	}
	g_signal_connect(webview, "decide-policy", G_CALLBACK(cv_decide_policy), NULL);
	g_signal_connect(win, "destroy", G_CALLBACK(cv_on_destroy), NULL);

	gtk_container_add(GTK_CONTAINER(win), GTK_WIDGET(webview));
	if (url && url[0] != '\0') {
		webkit_web_view_load_uri(webview, url);
	}
	if (!start_hidden) {
		gtk_widget_show_all(win);
	} else {
		gtk_widget_realize(win);
	}

	gtk_main();

	if (cv_allowed_origin) {
		free(cv_allowed_origin);
		cv_allowed_origin = NULL;
	}
	return 0;
}
*/
import "C"

import (
	_ "embed"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"cloudvault/internal/engine"
	"cloudvault/internal/webui"
)

//go:embed icon.png
var linuxIconPNG []byte

//export goCVOpenExternal
func goCVOpenExternal(raw *C.char) {
	if raw == nil {
		return
	}
	uri := strings.TrimSpace(C.GoString(raw))
	if uri == "" {
		return
	}
	go webui.OpenExternalURL(uri)
}

func hasLinuxDisplay() bool {
	return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
}

func hasNvidiaDriver() bool {
	for _, p := range []string{"/dev/nvidia0", "/proc/driver/nvidia/version"} {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	return false
}

func applyLinuxWebKitEnv(softwareGL bool) {
	if os.Getenv("WEBKIT_DISABLE_DMABUF_RENDERER") == "" && hasNvidiaDriver() {
		_ = os.Setenv("WEBKIT_DISABLE_DMABUF_RENDERER", "1")
	}
	if softwareGL && os.Getenv("WEBKIT_DISABLE_COMPOSITING_MODE") == "" {
		_ = os.Setenv("WEBKIT_DISABLE_COMPOSITING_MODE", "1")
	}
}

func originOfURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func runWithTray(eng *engine.Engine, ui *webui.Server, _ string, hidden bool, sigCh <-chan os.Signal, shutdown func()) {
	eng.SetHasTray(false)

	if !hasLinuxDisplay() {
		setInstanceShowHandler(func() {
			go webui.OpenAppWindow(ui.LaunchURL())
		})
		if !hidden {
			go webui.OpenAppWindow(ui.LaunchURL())
		}
		fmt.Printf("CloudVault Drive running (headless — no DISPLAY/WAYLAND_DISPLAY). Dashboard: %s\n", ui.LaunchURL())
		select {
		case <-sigCh:
		case <-ui.QuitCh():
		}
		shutdown()
		return
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	applyLinuxWebKitEnv(optSoftwareGL)

	var once sync.Once
	doShutdown := func() {
		once.Do(shutdown)
	}

	stopWatch := make(chan struct{})
	defer close(stopWatch)
	go func() {
		select {
		case <-sigCh:
			C.cv_schedule_quit()
		case <-ui.QuitCh():
			C.cv_schedule_quit()
		case <-stopWatch:
		}
	}()

	setInstanceShowHandler(func() {
		C.cv_schedule_show()
	})
	defer setInstanceShowHandler(nil)

	launchURL := ui.LaunchURL()
	origin := originOfURL(launchURL)
	cURL := C.CString(launchURL)
	cOrigin := C.CString(origin)
	defer C.free(unsafe.Pointer(cURL))
	defer C.free(unsafe.Pointer(cOrigin))

	var iconPtr *C.uchar
	var iconLen C.int
	if len(linuxIconPNG) > 0 {
		iconPtr = (*C.uchar)(unsafe.Pointer(&linuxIconPNG[0]))
		iconLen = C.int(len(linuxIconPNG))
	}
	startHidden := C.int(0)
	if hidden {
		startHidden = 1
	}

	rc := C.cv_run_window(cURL, cOrigin, iconPtr, iconLen, startHidden)
	if rc != 0 {
		// Fallback cleanly to headless mode if gtk_init_check failed.
		eng.Log("GTK initialization failed — falling back to browser/headless mode.")
		setInstanceShowHandler(func() {
			go webui.OpenAppWindow(launchURL)
		})
		if !hidden {
			go webui.OpenAppWindow(launchURL)
		}
		fmt.Printf("CloudVault Drive running (headless fallback). Dashboard: %s\n", launchURL)
		select {
		case <-sigCh:
		case <-ui.QuitCh():
		}
	}
	doShutdown()
}
