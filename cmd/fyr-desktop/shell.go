//go:build linux && cgo

package main

// The GTK side of the Linux app (decision 0038): a GtkApplication (one
// instance; a second start shows the first one's window) and an Ayatana
// AppIndicator (StatusNotifierItem) tray item. The notifications are
// internal/desktop/bus.go. The window is Chromium, which
// the Go side starts and drives (internal/desktop/chrome.go). Everything here runs on the
// GTK main thread; Go reaches it through the shell_* calls, which queue an
// idle callback, and GTK reaches Go through the go* exports in main.go.
// What it decides lives in internal/desktop.

/*
#cgo pkg-config: gtk+-3.0 ayatana-appindicator3-0.1
#include <stdlib.h>
#include <string.h>
#include <gtk/gtk.h>
#include <glib/gstdio.h>
#include <unistd.h>
#include <libayatana-appindicator/app-indicator.h>

extern void goStartup(void);
extern void goActivate(void);
extern void goMenu(int item);
extern void goPauseConfirmed(void);
extern void goTrayRow(char *path);
extern void goQuick(char *token);

enum { MENU_OPEN, MENU_BROWSER, MENU_PAUSE, MENU_LOG, MENU_QUIT, MENU_QUICK };

static GtkApplication *app;
static AppIndicator *ind;
static GtkWidget *status_item, *pause_item;
enum { WAIT_ROWS = 10 }; // desktop.TrayLines
static GtkWidget *wait_sep, *wait_head, *wait_rows[WAIT_ROWS];
static char *icon_dir; // where the tray finds its icons: the app's, and the ones with a count
static char *icon_path;
static int start_hidden;
static int start_quick; // -quick: open quick entry, here or in the running app

static void quit_app(void) { g_application_quit(G_APPLICATION(app)); }

static void open_uri(const char *uri) {
	GError *err = NULL;
	if (!g_app_info_launch_default_for_uri(uri, NULL, &err)) {
		g_warning("fyr-desktop: open %s: %s", uri, err ? err->message : "?");
		g_clear_error(&err);
	}
}

static void open_external(const char *uri) {
	char *scheme = uri ? g_uri_parse_scheme(uri) : NULL;
	if (!scheme || (g_ascii_strcasecmp(scheme, "http") != 0 &&
	                g_ascii_strcasecmp(scheme, "https") != 0 &&
	                g_ascii_strcasecmp(scheme, "mailto") != 0)) {
		g_warning("fyr-desktop: blocked external URI scheme: %s", scheme ? scheme : "(none)");
		g_free(scheme);
		return;
	}
	g_free(scheme);
	open_uri(uri);
}

static void open_local_file(const char *uri) {
	char *scheme = uri ? g_uri_parse_scheme(uri) : NULL;
	if (!scheme || g_ascii_strcasecmp(scheme, "file") != 0) {
		g_warning("fyr-desktop: blocked non-file URI for local open: %s", scheme ? scheme : "(none)");
		g_free(scheme);
		return;
	}
	g_free(scheme);
	open_uri(uri);
}

static void on_menu(GtkMenuItem *i, gpointer item) { goMenu(GPOINTER_TO_INT(item)); }

static GtkWidget *menu_item(GtkWidget *menu, const char *label, int item) {
	GtkWidget *i = gtk_menu_item_new_with_label(label);
	if (item >= 0) g_signal_connect(i, "activate", G_CALLBACK(on_menu), GINT_TO_POINTER(item));
	gtk_menu_shell_append(GTK_MENU_SHELL(menu), i);
	return i;
}

static void on_wait_row(GtkMenuItem *i, gpointer d) {
	const char *path = g_object_get_data(G_OBJECT(i), "path");
	if (path) goTrayRow((char *)path);
}

// make_icon_dir is a folder of this session's with the app's icon in it; the
// tray looks for every icon of the item in one folder.
static void make_icon_dir(void) {
	char *dir = g_build_filename(g_get_user_runtime_dir(), "fyr-desktop", NULL);
	char *link = g_build_filename(dir, "io.github.meros.Fyr.png", NULL);
	gboolean ok = g_mkdir_with_parents(dir, 0700) == 0;
	if (ok && icon_path && icon_path[0] != '\0') {
		g_unlink(link);
		ok = symlink(icon_path, link) == 0;
	}
	if (ok) icon_dir = g_strdup(dir);
	g_free(link);
	g_free(dir);
}

// badge_icon draws the app's icon with the count on it, once per count, and
// returns its name in icon_dir (a name of its own: trays keep what they have
// read under a name), NULL when it cannot.
static char *badge_icon(const char *count) {
	if (!icon_dir) return NULL;
	char *name = g_strdup_printf("fyr-waiting-%s", count);
	if (g_str_has_suffix(name, "+")) name[strlen(name) - 1] = 'p';
	char *file = g_strdup_printf("%s/%s.png", icon_dir, name);
	const double size = 64, r = 20, c = size - r;
	cairo_surface_t *s = cairo_image_surface_create(CAIRO_FORMAT_ARGB32, size, size);
	cairo_t *cr = cairo_create(s);
	GdkPixbuf *app_icon = icon_path && icon_path[0] != '\0' ? gdk_pixbuf_new_from_file_at_size(icon_path, size, size, NULL) : NULL;
	if (app_icon) {
		gdk_cairo_set_source_pixbuf(cr, app_icon, 0, 0);
		cairo_paint(cr);
		g_object_unref(app_icon);
	}
	cairo_set_operator(cr, CAIRO_OPERATOR_CLEAR); // a gap around the badge, on a panel of any colour
	cairo_arc(cr, c, c, r + 4, 0, 2 * G_PI);
	cairo_fill(cr);
	cairo_set_operator(cr, CAIRO_OPERATOR_OVER);
	cairo_set_source_rgb(cr, 0.94, 0.66, 0.24);
	cairo_arc(cr, c, c, r, 0, 2 * G_PI);
	cairo_fill(cr);
	cairo_set_source_rgb(cr, 0.12, 0.09, 0.06);
	cairo_select_font_face(cr, "sans-serif", CAIRO_FONT_SLANT_NORMAL, CAIRO_FONT_WEIGHT_BOLD);
	cairo_set_font_size(cr, strlen(count) > 1 ? 25 : 32);
	cairo_text_extents_t e;
	cairo_text_extents(cr, count, &e);
	cairo_move_to(cr, c - e.width / 2 - e.x_bearing, c - e.height / 2 - e.y_bearing);
	cairo_show_text(cr, count);
	cairo_destroy(cr);
	gboolean ok = cairo_surface_write_to_png(s, file) == CAIRO_STATUS_SUCCESS;
	cairo_surface_destroy(s);
	g_free(file);
	if (ok) return name;
	g_free(name);
	return NULL;
}

// set_waiting shows what waits: head and a line each, and the count on the
// icon. The items are there from the start and only shown or hidden, so a menu
// that is open keeps its other lines under the pointer's.
static void set_waiting(const char *head, char **labels, char **paths, const char *badge) {
	gboolean any = head[0] != '\0';
	int n = any ? g_strv_length(labels) : 0;
	if (any) gtk_menu_item_set_label(GTK_MENU_ITEM(wait_head), head);
	for (int i = 0; i < WAIT_ROWS; i++) {
		if (i < n) {
			gtk_menu_item_set_label(GTK_MENU_ITEM(wait_rows[i]), labels[i]);
			g_object_set_data_full(G_OBJECT(wait_rows[i]), "path", g_strdup(paths[i]), g_free);
		}
		gtk_widget_set_visible(wait_rows[i], i < n);
	}
	gtk_widget_set_visible(wait_head, any);
	gtk_widget_set_visible(wait_sep, any);
	char *title = any ? g_strdup_printf("Fyr: %s", head) : g_strdup("Fyr");
	app_indicator_set_title(ind, title);
	g_free(title);
	if (any) {
		char *icon = badge_icon(badge);
		app_indicator_set_attention_icon_full(ind, icon ? icon : "io.github.meros.Fyr", head);
		g_free(icon);
	}
	app_indicator_set_status(ind, any ? APP_INDICATOR_STATUS_ATTENTION : APP_INDICATOR_STATUS_ACTIVE);
}

static void make_tray(void) {
	make_icon_dir();
	if (icon_dir && icon_path && icon_path[0] != '\0') {
		ind = app_indicator_new_with_path("io.github.meros.Fyr", "io.github.meros.Fyr", APP_INDICATOR_CATEGORY_APPLICATION_STATUS, icon_dir);
	} else {
		ind = app_indicator_new("io.github.meros.Fyr", "io.github.meros.Fyr", APP_INDICATOR_CATEGORY_APPLICATION_STATUS);
	}
	app_indicator_set_title(ind, "Fyr");
	GtkWidget *m = gtk_menu_new();
	GtkWidget *open = menu_item(m, "Open Fyr", MENU_OPEN);
	menu_item(m, "New thread…", MENU_QUICK);
	wait_sep = gtk_separator_menu_item_new();
	gtk_menu_shell_append(GTK_MENU_SHELL(m), wait_sep);
	wait_head = menu_item(m, "", -1);
	gtk_widget_set_sensitive(wait_head, FALSE);
	for (int i = 0; i < WAIT_ROWS; i++) {
		wait_rows[i] = menu_item(m, "", -1);
		g_signal_connect(wait_rows[i], "activate", G_CALLBACK(on_wait_row), NULL);
	}
	gtk_menu_shell_append(GTK_MENU_SHELL(m), gtk_separator_menu_item_new());
	menu_item(m, "Open in Browser", MENU_BROWSER);
	status_item = menu_item(m, "Fyr", -1);
	gtk_widget_set_sensitive(status_item, FALSE);
	pause_item = menu_item(m, "Pause", MENU_PAUSE);
	menu_item(m, "Show Log", MENU_LOG);
	gtk_menu_shell_append(GTK_MENU_SHELL(m), gtk_separator_menu_item_new());
	menu_item(m, "Quit Fyr (agents keep running)", MENU_QUIT);
	gtk_widget_show_all(m);
	set_waiting("", NULL, NULL, "");
	app_indicator_set_menu(ind, GTK_MENU(m));
	app_indicator_set_secondary_activate_target(ind, open); // a middle click opens the window
}

static void on_startup(GApplication *a, gpointer d) {
	g_application_hold(a); // the app lives in the tray when the window is closed
	make_tray();
	goStartup();
}

// The first activation of an app started with -background (autostart)
// leaves the window hidden; every later one (a second start) shows it.
static void on_activate(GApplication *a, gpointer d) {
	if (start_quick) {
		start_quick = start_hidden = 0;
		goQuick("");
		return;
	}
	if (start_hidden) {
		start_hidden = 0;
		return;
	}
	goActivate();
}

// A second start with -quick, and nothing else, activates this action.
static void on_quick(GSimpleAction *a, GVariant *token, gpointer d) {
	goQuick((char *)g_variant_get_string(token, NULL));
}

static int shell_run(char *icon, char *entry, int hidden, int quick) {
	icon_path = icon;
	start_hidden = hidden;
	start_quick = quick;
	g_set_application_name("Fyr");
	g_set_prgname(entry); // the app id of the dialogs, the same as the window's
	#if GLIB_CHECK_VERSION(2, 74, 0)
	app = gtk_application_new("io.github.meros.Fyr", G_APPLICATION_DEFAULT_FLAGS);
#else
	app = gtk_application_new("io.github.meros.Fyr", G_APPLICATION_FLAGS_NONE); // Ubuntu 22.04's GLib 2.72
#endif
	g_signal_connect(app, "startup", G_CALLBACK(on_startup), NULL);
	g_signal_connect(app, "activate", G_CALLBACK(on_activate), NULL);
	GSimpleAction *q = g_simple_action_new("quick", G_VARIANT_TYPE_STRING);
	g_signal_connect(q, "activate", G_CALLBACK(on_quick), NULL);
	g_action_map_add_action(G_ACTION_MAP(app), G_ACTION(q));
	if (quick) {
		const char *token = g_getenv("XDG_ACTIVATION_TOKEN"); // GTK takes it out of the environment when it starts
		GVariant *arg = g_variant_ref_sink(g_variant_new_string(token ? token : ""));
		GError *err = NULL;
		if (!g_application_register(G_APPLICATION(app), NULL, &err)) {
			g_warning("fyr-desktop: %s", err ? err->message : "cannot register");
			return 1;
		}
		if (g_application_get_is_remote(G_APPLICATION(app))) {
			g_action_group_activate_action(G_ACTION_GROUP(app), "quick", arg);
			g_dbus_connection_flush_sync(g_application_get_dbus_connection(G_APPLICATION(app)), NULL, NULL);
			return 0;
		}
	}
	char *argv[] = {"fyr-desktop", NULL};
	int status = g_application_run(G_APPLICATION(app), 1, argv);
	g_object_unref(app);
	return status;
}

// ---- calls from Go, run on the main thread ----

enum { OP_STATUS, OP_OPEN_URI, OP_OPEN_FILE, OP_QUIT, OP_WAITING, OP_CONFIRM_PAUSE, OP_ERROR };

typedef struct {
	int op;
	char *a, *b, *c, *d;
	int i;
} shell_op;

static void on_pause_response(GtkDialog *d, gint resp, gpointer data) {
	gtk_widget_destroy(GTK_WIDGET(d));
	if (resp == GTK_RESPONSE_ACCEPT) goPauseConfirmed();
}

static void show_confirm_pause(void) {
	GtkWidget *d = gtk_message_dialog_new(NULL, 0, GTK_MESSAGE_WARNING, GTK_BUTTONS_NONE, "Pause Fyr?");
	gtk_message_dialog_format_secondary_text(GTK_MESSAGE_DIALOG(d),
		"Fyr stops on this machine, with every running agent, until you resume it here.");
	gtk_dialog_add_button(GTK_DIALOG(d), "Cancel", GTK_RESPONSE_CANCEL);
	gtk_dialog_add_button(GTK_DIALOG(d), "Pause", GTK_RESPONSE_ACCEPT);
	gtk_dialog_set_default_response(GTK_DIALOG(d), GTK_RESPONSE_CANCEL);
	g_signal_connect(d, "response", G_CALLBACK(on_pause_response), NULL);
	gtk_widget_show_all(d);
}

static void show_error_dialog(const char *title, const char *detail) {
	GtkWidget *d = gtk_message_dialog_new(NULL, 0, GTK_MESSAGE_ERROR, GTK_BUTTONS_CLOSE, "%s", title ? title : "Fyr");
	if (detail && detail[0] != '\0') {
		gtk_message_dialog_format_secondary_text(GTK_MESSAGE_DIALOG(d), "%s", detail);
	}
	g_signal_connect(d, "response", G_CALLBACK(gtk_widget_destroy), NULL);
	gtk_widget_show_all(d);
}

static gboolean run_op(gpointer p) {
	shell_op *o = p;
	switch (o->op) {
	case OP_STATUS:
		gtk_menu_item_set_label(GTK_MENU_ITEM(status_item), o->a);
		gtk_menu_item_set_label(GTK_MENU_ITEM(pause_item), o->b);
		gtk_widget_set_sensitive(pause_item, o->i);
		break;
	case OP_OPEN_URI: open_external(o->a); break;
	case OP_OPEN_FILE: open_local_file(o->a); break;
	case OP_QUIT: quit_app(); break;
	case OP_WAITING: {
		char **labels = g_strsplit(o->b, "\n", -1), **paths = g_strsplit(o->c, "\n", -1);
		set_waiting(o->a, labels, paths, o->d);
		g_strfreev(labels);
		g_strfreev(paths);
		break;
	}
	case OP_CONFIRM_PAUSE: show_confirm_pause(); break;
	case OP_ERROR: show_error_dialog(o->a, o->b); break;
	}
	free(o->a);
	free(o->b);
	free(o->c);
	free(o->d);
	free(o);
	return G_SOURCE_REMOVE;
}

static void shell_op_post(int op, char *a, char *b, char *c, char *d, int i) {
	shell_op *o = calloc(1, sizeof *o);
	o->op = op; o->a = a; o->b = b; o->c = c; o->d = d; o->i = i;
	g_idle_add(run_op, o);
}
*/
import "C"

import (
	"log"
	"runtime"
	"strings"

	"github.com/meros/fyr/internal/desktop"
)

// GTK runs on the process's first thread.
func init() { runtime.LockOSThread() }

// cstr is a C copy of s; the main-thread op frees it.
func cstr(s string) *C.char { return C.CString(s) }

func shellRun(icon string, hidden, quick bool) int {
	hd, q := 0, 0
	if quick {
		q = 1
	}
	if hidden {
		hd = 1
	}
	// These live as long as the process.
	return int(C.shell_run(cstr(icon), cstr(desktop.AppID), C.int(hd), C.int(q)))
}

func shellOpenURI(uri string) {
	if !desktop.AllowedExternalURI(uri) {
		log.Printf("fyr-desktop: blocked external URI %q", uri)
		return
	}
	if openLinks != "" {
		err := desktop.OpenWith(openLinks, uri)
		if err == nil {
			return
		}
		log.Printf("fyr-desktop: open links with the desktop's own way: %v", err)
	}
	C.shell_op_post(C.OP_OPEN_URI, cstr(uri), nil, nil, nil, 0)
}
func shellOpenFile(uri string) { C.shell_op_post(C.OP_OPEN_FILE, cstr(uri), nil, nil, nil, 0) }
func shellQuit()               { C.shell_op_post(C.OP_QUIT, nil, nil, nil, nil, 0) }

func shellStatus(words, pause string, canPause bool) {
	i := 0
	if canPause {
		i = 1
	}
	C.shell_op_post(C.OP_STATUS, cstr(words), cstr(pause), nil, nil, C.int(i))
}

// shellWaiting puts what waits in the tray.
func shellWaiting(w desktop.Waiting) {
	head, lines := desktop.TrayList(w)
	labels, paths := make([]string, len(lines)), make([]string, len(lines))
	for i, l := range lines {
		labels[i], paths[i] = l.Label, l.Path
	}
	C.shell_op_post(C.OP_WAITING, cstr(head), cstr(strings.Join(labels, "\n")), cstr(strings.Join(paths, "\n")), cstr(desktop.Badge(w.Count)), 0)
}

func shellConfirmPause() {
	C.shell_op_post(C.OP_CONFIRM_PAUSE, nil, nil, nil, nil, 0)
}

func shellError(title, detail string) {
	C.shell_op_post(C.OP_ERROR, cstr(title), cstr(detail), nil, nil, 0)
}
