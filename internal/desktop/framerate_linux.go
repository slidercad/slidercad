//go:build linux && cgo && !gtk3 && !purego && !server

package desktop

/*
#cgo pkg-config: gtk4 webkitgtk-6.0
#include <gtk/gtk.h>
#include <webkit/webkit.h>

static WebKitWebView *find_web_view(GtkWidget *widget) {
	if (WEBKIT_IS_WEB_VIEW(widget)) return WEBKIT_WEB_VIEW(widget);
	for (GtkWidget *child = gtk_widget_get_first_child(widget); child; child = gtk_widget_get_next_sibling(child)) {
		WebKitWebView *found = find_web_view(child);
		if (found) return found;
	}
	return NULL;
}

static void on_default_size_set(GtkWindow *window, GParamSpec *pspec, gpointer data) {
	WebKitWebView *web_view = find_web_view(GTK_WIDGET(window));
	if (!web_view) return;
	WebKitFeatureList *features = webkit_settings_get_all_features();
	for (gsize i = 0; i < webkit_feature_list_get_length(features); i++) {
		WebKitFeature *feature = webkit_feature_list_get(features, i);
		if (g_str_equal(webkit_feature_get_identifier(feature), "PreferPageRenderingUpdatesNear60FPS")) {
			webkit_settings_set_feature_enabled(webkit_web_view_get_settings(web_view), feature, FALSE);
		}
	}
	webkit_feature_list_unref(features);
	g_signal_handlers_disconnect_by_func(window, on_default_size_set, data);
}

static gboolean on_window_added(GSignalInvocationHint *hint, guint n_values, const GValue *values, gpointer data) {
	g_signal_connect(g_value_get_object(&values[1]), "notify::default-width", G_CALLBACK(on_default_size_set), NULL);
	return FALSE; // the app has only one window
}

static void uncap_frame_rate(void) {
	// Hooked on the type, as Wails creates the GtkApplication only when the app runs.
	g_type_class_unref(g_type_class_ref(GTK_TYPE_APPLICATION));
	g_signal_add_emission_hook(g_signal_lookup("window-added", GTK_TYPE_APPLICATION), 0, on_window_added, NULL, NULL);
}
*/
import "C"

// uncapFrameRate lets the page draw faster than the 60 or so frames a second WebKitGTK holds it to by
// default, which on a 240 Hz screen came out as 30. Call it before the window is created.
//
// WebKit reads the setting when the first page loads and ignores later changes. Wails has no option for
// it and no event that early, but sets the window's default size between adding the web view and loading the page.
func uncapFrameRate() {
	C.uncap_frame_rate()
}
