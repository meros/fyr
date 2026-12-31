//go:build linux && cgo

package main

// Quick entry's window (decision 0057, V0.linux-quick-entry): a small GTK
// window, so it opens at once. With layer-shell it lies above the other
// windows; without it (GNOME) it is a normal window that asks for focus with
// the press's activation token. It opens only from the owner's press, and it is
// hidden, not destroyed, so what is written stays. What it holds and sends is
// internal/desktop/quick.go. Everything here runs on the GTK main thread.

/*
#cgo pkg-config: gtk+-3.0 gtk-layer-shell-0
#include <stdlib.h>
#include <string.h>
#include <gtk/gtk.h>
#include <gtk-layer-shell.h>

extern void goQuickText(char *text);
extern void goQuickImage(char *png, int n);
extern void goQuickClearImages(void);
extern void goQuickChoose(char *ref);
extern void goQuickSend(void);
extern void goQuickRow(char *ref);
extern void goQuickLost(char *why);
extern void goActivationToken(char *token);

static GtkWidget *win, *card, *view, *placeholder, *view_scroll, *list, *list_scroll, *combo, *pics, *hint, *error_label, *foot;
static GtkTextBuffer *buf;
static gboolean busy, layered, filling, has_rows;

static const char *css =
	".fyrq{background:transparent}"
	".fyrq .card{background:#fffdf9;color:#1e1b18;border:1px solid #d9a24a;border-radius:14px;font-size:14px}"
	".fyrq textview,.fyrq textview text{background:transparent;color:#1e1b18;caret-color:#b86a00;font-size:17px}"
	".fyrq .ph{color:#645e57;font-size:17px}"
	".fyrq .mut{color:#645e57;font-size:13px}"
	".fyrq .err{color:#a3281a;font-size:13px}"
	".fyrq list{background:transparent}"
	".fyrq row{padding:8px 18px;background:transparent;color:#1e1b18}"
	".fyrq row:selected,.fyrq row:hover{background:#f3eadb;color:#1e1b18}"
	".fyrq .tt{font-weight:600;font-size:14px}"
	".fyrq .tag{background:#fbe6c3;color:#7a4300;border-radius:7px;padding:3px 9px;font-size:12px;font-weight:600}"
	".fyrq .foot{border-top:1px solid #e4dccf;padding:9px 18px}"
	".fyrq.dark .card{background:#211e1b;color:#efeae4;border-color:#8a6426}"
	".fyrq.dark textview,.fyrq.dark textview text{color:#efeae4;caret-color:#f5a524}"
	".fyrq.dark .ph,.fyrq.dark .mut{color:#aaa39a}"
	".fyrq.dark .err{color:#ff9c8a}"
	".fyrq.dark row{color:#efeae4}"
	".fyrq.dark row:selected,.fyrq.dark row:hover{background:#322c25;color:#efeae4}"
	".fyrq.dark .tag{background:#3a2d1a;color:#f5b54a}"
	".fyrq.dark .foot{border-top-color:#38332d}";

static void add_class(GtkWidget *w, const char *c) { gtk_style_context_add_class(gtk_widget_get_style_context(w), c); }

static GtkWidget *label(const char *text, const char *cls) {
	GtkWidget *l = gtk_label_new(text);
	gtk_label_set_xalign(GTK_LABEL(l), 0);
	add_class(l, cls);
	return l;
}

static void hide(void) { gtk_widget_hide(win); }

static gboolean written(void) { return gtk_text_buffer_get_char_count(buf) > 0; }

// room gives a scrolled widget its own height, and a scrollbar only past max:
// a window with layer-shell is as high as its smallest height.
static void room(GtkWidget *scroll, GtkWidget *w, int max) {
	int h = 0;
	gtk_widget_get_preferred_height_for_width(w, 524, NULL, &h);
	GtkPolicyType p = h > max ? GTK_POLICY_AUTOMATIC : GTK_POLICY_EXTERNAL;
	gtk_scrolled_window_set_policy(GTK_SCROLLED_WINDOW(scroll), GTK_POLICY_NEVER, p);
	gtk_scrolled_window_set_min_content_height(GTK_SCROLLED_WINDOW(scroll), MIN(h, max));
}

// fit makes the window as high as what it holds. It runs when GTK is idle,
// once the text knows its lines.
static guint fitting;
static gboolean fit(gpointer d) {
	fitting = 0;
	room(view_scroll, view, 260);
	room(list_scroll, list, 330);
	gtk_window_resize(GTK_WINDOW(win), 560, 1);
	return G_SOURCE_REMOVE;
}

// The list shows only while nothing is written.
static void arrange(void) {
	gboolean w = written();
	gtk_widget_set_visible(placeholder, !w);
	gtk_widget_set_visible(list_scroll, has_rows && !w);
	gtk_label_set_text(GTK_LABEL(hint), busy ? "Starting…" : has_rows && !w ? "↓ to pick · Esc closes" : "Enter starts it · Esc closes");
	if (!fitting) fitting = g_idle_add_full(G_PRIORITY_LOW, fit, NULL, NULL);
}

static void set_error(const char *e) {
	gtk_label_set_text(GTK_LABEL(error_label), e ? e : "");
	gtk_widget_set_visible(error_label, e && *e);
	arrange();
}

static void on_changed(GtkTextBuffer *b, gpointer d) {
	GtkTextIter s, e;
	gtk_text_buffer_get_bounds(b, &s, &e);
	char *t = gtk_text_buffer_get_text(b, &s, &e, FALSE);
	if (!filling) {
		goQuickText(t);
		set_error(NULL);
	}
	g_free(t);
	arrange();
}

static GtkListBoxRow *row_at(int i) { return gtk_list_box_get_row_at_index(GTK_LIST_BOX(list), i); }

static gboolean on_view_key(GtkWidget *w, GdkEventKey *ev, gpointer d) {
	if ((ev->keyval == GDK_KEY_Return || ev->keyval == GDK_KEY_KP_Enter) && !(ev->state & GDK_SHIFT_MASK)) {
		// An input method that is composing takes Enter first.
		if (!gtk_text_view_im_context_filter_keypress(GTK_TEXT_VIEW(view), ev) && !busy) goQuickSend();
		return TRUE;
	}
	if (ev->keyval == GDK_KEY_Down && !written() && has_rows) {
		gtk_list_box_select_row(GTK_LIST_BOX(list), row_at(0));
		gtk_widget_grab_focus(GTK_WIDGET(row_at(0)));
		return TRUE;
	}
	return FALSE;
}

static void on_row(GtkListBox *l, GtkListBoxRow *r, gpointer d) {
	// Fyr's window gets the focus through this press's token.
	GdkAppLaunchContext *ctx = gdk_display_get_app_launch_context(gdk_display_get_default());
	GAppInfo *info = g_app_info_create_from_commandline("fyr-desktop", "Fyr", G_APP_INFO_CREATE_SUPPORTS_STARTUP_NOTIFICATION, NULL);
	if (info) {
		char *tok = g_app_launch_context_get_startup_notify_id(G_APP_LAUNCH_CONTEXT(ctx), info, NULL);
		if (tok) goActivationToken(tok);
		g_free(tok);
		g_object_unref(info);
	}
	g_object_unref(ctx);
	goQuickRow(g_object_get_data(G_OBJECT(r), "ref"));
	hide();
}

static gboolean on_list_key(GtkWidget *w, GdkEventKey *ev, gpointer d) {
	GtkListBoxRow *r = gtk_list_box_get_selected_row(GTK_LIST_BOX(list));
	if (r && (ev->keyval == GDK_KEY_Return || ev->keyval == GDK_KEY_KP_Enter)) {
		on_row(GTK_LIST_BOX(list), r, NULL);
		return TRUE;
	}
	if (ev->keyval == GDK_KEY_Up && (!r || gtk_list_box_row_get_index(r) == 0)) {
		gtk_list_box_unselect_all(GTK_LIST_BOX(list));
		gtk_widget_grab_focus(view);
		return TRUE;
	}
	return FALSE;
}

// After the focused widget: an open project list or an input method closes
// itself with Escape first.
static gboolean on_win_key(GtkWidget *w, GdkEventKey *ev, gpointer d) {
	if (ev->keyval != GDK_KEY_Escape) return FALSE;
	hide();
	return TRUE;
}

static void on_choose(GtkComboBox *c, gpointer d) {
	const char *id = gtk_combo_box_get_active_id(c);
	if (!filling && id) {
		goQuickChoose((char *)id);
		set_error(NULL);
	}
}

static void got_image(GtkClipboard *c, GdkPixbuf *p, gpointer d) {
	char *b = NULL;
	gsize n = 0;
	if (p && gdk_pixbuf_save_to_buffer(p, &b, &n, "png", NULL, NULL)) goQuickImage(b, (int)n);
	g_free(b);
}

static void got_targets(GtkClipboard *c, GdkAtom *t, gint n, gpointer d) {
	if (busy) return;
	if (n > 0 && !gtk_targets_include_text(t, n) && gtk_targets_include_image(t, n, FALSE))
		gtk_clipboard_request_image(c, got_image, NULL);
	else
		gtk_text_buffer_paste_clipboard(buf, c, NULL, TRUE);
}

static void on_paste(GtkTextView *v, gpointer d) {
	g_signal_stop_emission_by_name(v, "paste-clipboard");
	gtk_clipboard_request_targets(gtk_clipboard_get(GDK_SELECTION_CLIPBOARD), got_targets, NULL);
}

static void on_pics(GtkButton *b, gpointer d) { goQuickClearImages(); gtk_widget_grab_focus(view); }

// Layer-shell gives the keyboard at once only to a window that takes it whole.
// Once it has it, the other windows can be used again.
static gboolean on_focus_in(GtkWidget *w, GdkEventFocus *e, gpointer d) {
	if (layered) gtk_layer_set_keyboard_mode(GTK_WINDOW(win), GTK_LAYER_SHELL_KEYBOARD_MODE_ON_DEMAND);
	return FALSE;
}

static void build(void) {
	GtkCssProvider *p = gtk_css_provider_new();
	gtk_css_provider_load_from_data(p, css, -1, NULL);
	gtk_style_context_add_provider_for_screen(gdk_screen_get_default(), GTK_STYLE_PROVIDER(p), GTK_STYLE_PROVIDER_PRIORITY_APPLICATION);
	g_object_unref(p);

	win = gtk_window_new(GTK_WINDOW_TOPLEVEL);
	add_class(win, "fyrq");
	gtk_window_set_title(GTK_WINDOW(win), "Fyr: new thread");
	gtk_window_set_default_size(GTK_WINDOW(win), 560, -1);
	gtk_window_set_decorated(GTK_WINDOW(win), FALSE);
	gtk_window_set_type_hint(GTK_WINDOW(win), GDK_WINDOW_TYPE_HINT_DIALOG);
	gtk_window_set_position(GTK_WINDOW(win), GTK_WIN_POS_CENTER);
	gtk_window_set_skip_taskbar_hint(GTK_WINDOW(win), TRUE);
	GdkVisual *v = gdk_screen_get_rgba_visual(gdk_screen_get_default());
	if (v) gtk_widget_set_visual(win, v); // the rounded corners
	layered = gtk_layer_is_supported();
	if (layered) {
		gtk_layer_init_for_window(GTK_WINDOW(win));
		gtk_layer_set_namespace(GTK_WINDOW(win), "fyr-quick");
		gtk_layer_set_layer(GTK_WINDOW(win), GTK_LAYER_SHELL_LAYER_OVERLAY);
		gtk_layer_set_anchor(GTK_WINDOW(win), GTK_LAYER_SHELL_EDGE_TOP, TRUE);
		gtk_layer_set_margin(GTK_WINDOW(win), GTK_LAYER_SHELL_EDGE_TOP, 160);
	}
	g_signal_connect(win, "delete-event", G_CALLBACK(gtk_widget_hide_on_delete), NULL);
	g_signal_connect_after(win, "key-press-event", G_CALLBACK(on_win_key), NULL);
	g_signal_connect(win, "focus-in-event", G_CALLBACK(on_focus_in), NULL);

	card = gtk_box_new(GTK_ORIENTATION_VERTICAL, 0);
	add_class(card, "card");
	gtk_widget_set_size_request(card, 560, -1);
	gtk_container_add(GTK_CONTAINER(win), card);

	view = gtk_text_view_new();
	buf = gtk_text_view_get_buffer(GTK_TEXT_VIEW(view));
	gtk_text_view_set_wrap_mode(GTK_TEXT_VIEW(view), GTK_WRAP_WORD_CHAR);
	gtk_text_view_set_accepts_tab(GTK_TEXT_VIEW(view), FALSE);
	atk_object_set_name(gtk_widget_get_accessible(view), "What to do");
	g_signal_connect(buf, "changed", G_CALLBACK(on_changed), NULL);
	g_signal_connect(view, "key-press-event", G_CALLBACK(on_view_key), NULL);
	g_signal_connect(view, "paste-clipboard", G_CALLBACK(on_paste), NULL);
	view_scroll = gtk_scrolled_window_new(NULL, NULL);
	gtk_container_add(GTK_CONTAINER(view_scroll), view);
	GtkWidget *ov = gtk_overlay_new();
	g_object_set(ov, "margin-start", 18, "margin-end", 18, "margin-top", 16, "margin-bottom", 14, NULL);
	gtk_container_add(GTK_CONTAINER(ov), view_scroll);
	placeholder = label("Start something new", "ph");
	gtk_widget_set_halign(placeholder, GTK_ALIGN_START);
	gtk_widget_set_valign(placeholder, GTK_ALIGN_START);
	gtk_overlay_add_overlay(GTK_OVERLAY(ov), placeholder);
	gtk_overlay_set_overlay_pass_through(GTK_OVERLAY(ov), placeholder, TRUE);
	gtk_box_pack_start(GTK_BOX(card), ov, FALSE, FALSE, 0);

	list = gtk_list_box_new();
	g_signal_connect(list, "row-activated", G_CALLBACK(on_row), NULL);
	g_signal_connect(list, "key-press-event", G_CALLBACK(on_list_key), NULL);
	list_scroll = gtk_scrolled_window_new(NULL, NULL);
	gtk_container_add(GTK_CONTAINER(list_scroll), list);
	gtk_box_pack_start(GTK_BOX(card), list_scroll, FALSE, FALSE, 0);

	error_label = label("", "err");
	gtk_label_set_line_wrap(GTK_LABEL(error_label), TRUE);
	gtk_label_set_max_width_chars(GTK_LABEL(error_label), 60);
	g_object_set(error_label, "margin-start", 18, "margin-end", 18, "margin-bottom", 10, NULL);
	gtk_box_pack_start(GTK_BOX(card), error_label, FALSE, FALSE, 0);

	foot = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 12);
	add_class(foot, "foot");
	combo = gtk_combo_box_text_new();
	atk_object_set_name(gtk_widget_get_accessible(combo), "Project");
	GList *cells = gtk_cell_layout_get_cells(GTK_CELL_LAYOUT(combo));
	if (cells) g_object_set(cells->data, "ellipsize", PANGO_ELLIPSIZE_END, "max-width-chars", 26, NULL);
	g_list_free(cells);
	g_signal_connect(combo, "changed", G_CALLBACK(on_choose), NULL);
	gtk_box_pack_start(GTK_BOX(foot), combo, FALSE, FALSE, 0);
	pics = gtk_button_new_with_label("");
	gtk_widget_set_tooltip_text(pics, "Remove the pictures");
	g_signal_connect(pics, "clicked", G_CALLBACK(on_pics), NULL);
	gtk_box_pack_start(GTK_BOX(foot), pics, FALSE, FALSE, 0);
	hint = label("", "mut");
	gtk_box_pack_end(GTK_BOX(foot), hint, FALSE, FALSE, 0);
	gtk_box_pack_start(GTK_BOX(card), foot, FALSE, FALSE, 0);

	gtk_widget_show_all(card);
	gtk_widget_hide(error_label);
	gtk_widget_hide(pics);
}

// ---- calls from Go, run on the main thread ----

enum { Q_BUILD, Q_OPEN, Q_PROJECTS, Q_BUSY, Q_DONE, Q_FAIL, Q_PICS };

// q_op carries lists as arrays that end in NULL; free_op frees all of it.
typedef struct {
	int op, i;
	char *a;
	char **l[4];
} q_op;

static char **q_list(int n) { return calloc(n + 1, sizeof(char *)); }
static void q_set(char **l, int i, char *s) { l[i] = s; }

static void q_free(q_op *o) {
	free(o->a);
	for (int k = 0; k < 4; k++) {
		for (char **s = o->l[k]; s && *s; s++) free(*s);
		free(o->l[k]);
	}
	free(o);
}

static void drop_row(GtkWidget *w, gpointer d) { gtk_widget_destroy(w); }

// The rows are those of the moment it opened: a row that arrives or goes while
// the owner looks would change what their next key opens (U26).
static void set_rows(q_op *o) {
	gtk_container_foreach(GTK_CONTAINER(list), drop_row, NULL);
	int n = 0;
	for (; o->l[0] && o->l[0][n]; n++) {
		GtkWidget *r = gtk_list_box_row_new(), *h = gtk_box_new(GTK_ORIENTATION_HORIZONTAL, 12), *v = gtk_box_new(GTK_ORIENTATION_VERTICAL, 0);
		GtkWidget *t = label(o->l[1][n], "tt"), *s = label(o->l[2][n], "mut"), *m = label(o->l[3][n], "tag");
		gtk_label_set_ellipsize(GTK_LABEL(t), PANGO_ELLIPSIZE_END);
		gtk_label_set_ellipsize(GTK_LABEL(s), PANGO_ELLIPSIZE_END);
		gtk_widget_set_valign(m, GTK_ALIGN_CENTER);
		gtk_box_pack_start(GTK_BOX(v), t, FALSE, FALSE, 0);
		if (*o->l[2][n]) gtk_box_pack_start(GTK_BOX(v), s, FALSE, FALSE, 0);
		else gtk_widget_destroy(g_object_ref_sink(s));
		gtk_box_pack_start(GTK_BOX(h), v, TRUE, TRUE, 0);
		if (*o->l[3][n]) gtk_box_pack_end(GTK_BOX(h), m, FALSE, FALSE, 0);
		else gtk_widget_destroy(g_object_ref_sink(m));
		gtk_container_add(GTK_CONTAINER(r), h);
		g_object_set_data_full(G_OBJECT(r), "ref", g_strdup(o->l[0][n]), g_free);
		gtk_container_add(GTK_CONTAINER(list), r);
		gtk_widget_show_all(r);
	}
	has_rows = n > 0;
	gtk_label_set_text(GTK_LABEL(placeholder), has_rows ? "Start something new, or pick below" : "Start something new");
}

static void open_win(q_op *o) {
	gboolean shown = gtk_widget_get_visible(win);
	if (shown && gtk_window_is_active(GTK_WINDOW(win))) { // the same key closes it
		hide();
		return;
	}
	if (!shown) {
		set_rows(o);
		if (o->i) add_class(win, "dark");
		else gtk_style_context_remove_class(gtk_widget_get_style_context(win), "dark");
		g_object_set(gtk_settings_get_default(), "gtk-application-prefer-dark-theme", o->i, NULL);
	}
	if (layered) gtk_layer_set_keyboard_mode(GTK_WINDOW(win), GTK_LAYER_SHELL_KEYBOARD_MODE_EXCLUSIVE);
	if (o->a && *o->a) gtk_window_set_startup_id(GTK_WINDOW(win), o->a);
	arrange();
	gtk_widget_grab_focus(view);
	gtk_window_present(GTK_WINDOW(win));
}

static void set_projects(q_op *o) {
	gboolean open = FALSE;
	g_object_get(combo, "popup-shown", &open, NULL);
	if (open) return; // the owner is choosing; the next opening has the new list
	filling = TRUE;
	gtk_combo_box_text_remove_all(GTK_COMBO_BOX_TEXT(combo));
	for (int n = 0; o->l[0] && o->l[0][n]; n++)
		gtk_combo_box_text_append(GTK_COMBO_BOX_TEXT(combo), o->l[0][n], o->l[1][n]);
	gtk_combo_box_set_active_id(GTK_COMBO_BOX(combo), o->a);
	gtk_widget_set_visible(combo, o->l[0] && o->l[0][0]);
	filling = FALSE;
}

static void set_busy(gboolean b) {
	busy = b;
	gtk_text_view_set_editable(GTK_TEXT_VIEW(view), !b); // keeps the focus, unlike insensitive
	gtk_widget_set_sensitive(combo, !b);
	gtk_widget_set_sensitive(pics, !b);
	arrange();
}

static gboolean run_q(gpointer p) {
	q_op *o = p;
	if (!win) build();
	switch (o->op) {
	case Q_BUILD: break;
	case Q_OPEN: open_win(o); break;
	case Q_PROJECTS: set_projects(o); break;
	case Q_BUSY:
		set_error(NULL);
		set_busy(TRUE);
		break;
	case Q_DONE:
		filling = TRUE;
		gtk_text_buffer_set_text(buf, "", -1);
		filling = FALSE;
		set_busy(FALSE);
		hide();
		break;
	case Q_FAIL:
		if (o->i) {
			set_busy(FALSE);
			// Closed while it was on its way: said beside what the owner does now.
			if (!gtk_widget_get_visible(win)) goQuickLost(o->a);
		}
		set_error(o->a);
		break;
	case Q_PICS: {
		char *t = o->i == 1 ? g_strdup("1 picture ✕") : g_strdup_printf("%d pictures ✕", o->i);
		gtk_button_set_label(GTK_BUTTON(pics), t);
		g_free(t);
		gtk_widget_set_visible(pics, o->i > 0);
		break;
	}
	}
	q_free(o);
	return G_SOURCE_REMOVE;
}

static void q_post(int op, int i, char *a, char **l0, char **l1, char **l2, char **l3) {
	q_op *o = calloc(1, sizeof *o);
	o->op = op; o->i = i; o->a = a;
	o->l[0] = l0; o->l[1] = l1; o->l[2] = l2; o->l[3] = l3;
	g_idle_add(run_q, o);
}
*/
import "C"

import (
	"strings"

	"github.com/meros/fyr/internal/desktop"
)

// clist is a C list of n lines; q_free frees it.
func clist(n int, at func(int) string) **C.char {
	l := C.q_list(C.int(n))
	for i := range n {
		// A line stays one line, and a NUL would cut it.
		C.q_set(l, C.int(i), C.CString(strings.Map(func(r rune) rune {
			if r < ' ' {
				return ' '
			}
			return r
		}, at(i))))
	}
	return l
}

func quickOpen(token string, dark bool, rows []desktop.WaitingRow) {
	d := 0
	if dark {
		d = 1
	}
	C.q_post(C.Q_OPEN, C.int(d), C.CString(token),
		clist(len(rows), func(i int) string { return rows[i].Ref }),
		clist(len(rows), func(i int) string { return rows[i].Title }),
		clist(len(rows), func(i int) string { return rows[i].Subject }),
		clist(len(rows), func(i int) string { return rows[i].Move }))
}

func quickProjects(ps []desktop.QuickProject, chosen string) {
	labels := desktop.ProjectLabels(ps)
	C.q_post(C.Q_PROJECTS, 0, C.CString(chosen),
		clist(len(ps), func(i int) string { return ps[i].Ref }),
		clist(len(ps), func(i int) string { return labels[i] }), nil, nil)
}

// quickBuild makes the window, hidden, so the first press shows it at once.
func quickBuild() { C.q_post(C.Q_BUILD, 0, nil, nil, nil, nil, nil) }

func quickBusy() { C.q_post(C.Q_BUSY, 0, nil, nil, nil, nil, nil) }
func quickDone() { C.q_post(C.Q_DONE, 0, nil, nil, nil, nil, nil) }

// quickSay shows a line in the window; quickFail also ends the sending.
func quickSay(why string)  { C.q_post(C.Q_FAIL, 0, C.CString(why), nil, nil, nil, nil) }
func quickFail(why string) { C.q_post(C.Q_FAIL, 1, C.CString(why), nil, nil, nil, nil) }
func quickPictures(n int)  { C.q_post(C.Q_PICS, C.int(n), nil, nil, nil, nil, nil) }
