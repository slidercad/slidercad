//go:build linux && cgo && !gtk3 && !purego && !server

package desktop

/*
#cgo pkg-config: gtk4
#include <gtk/gtk.h>

extern void mouseNavigationPressed(guint button);

// GDK's numbers for a mouse's back and forward buttons.
enum { MOUSE_BACK = 8, MOUSE_FORWARD = 9 };

static void on_pressed(GtkGestureClick *gesture, int n_press, double x, double y, gpointer data) {
	guint button = gtk_gesture_single_get_current_button(GTK_GESTURE_SINGLE(gesture));
	if (button != MOUSE_BACK && button != MOUSE_FORWARD) return;
	// Claiming the click keeps WebKit from also passing it on as a left one.
	gtk_gesture_set_state(GTK_GESTURE(gesture), GTK_EVENT_SEQUENCE_CLAIMED);
	mouseNavigationPressed(button);
}

static void watch_mouse_navigation(void *window) {
	GtkGesture *gesture = gtk_gesture_click_new();
	gtk_gesture_single_set_button(GTK_GESTURE_SINGLE(gesture), 0); // any button
	gtk_event_controller_set_propagation_phase(GTK_EVENT_CONTROLLER(gesture), GTK_PHASE_CAPTURE);
	g_signal_connect(gesture, "pressed", G_CALLBACK(on_pressed), NULL);
	gtk_widget_add_controller(GTK_WIDGET(window), GTK_EVENT_CONTROLLER(gesture));
}
*/
import "C"

import (
	"fmt"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// mouseNavigationWindow is the window the back and forward buttons act on: the app's only one.
var mouseNavigationWindow *application.WebviewWindow

// forwardMouseNavigation gives the page a mouse's back and forward buttons. WebKitGTK reports both
// as the left button, so the page cannot tell them from it or from each other.
func forwardMouseNavigation(win *application.WebviewWindow) {
	mouseNavigationWindow = win
	var once sync.Once
	// The native window exists by the time the page has loaded, which it does again on a reload.
	win.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) {
		once.Do(func() {
			application.InvokeSync(func() {
				if window := win.NativeWindow(); window != nil {
					C.watch_mouse_navigation(window)
				}
			})
		})
	})
}

//export mouseNavigationPressed
func mouseNavigationPressed(button C.guint) {
	domButton := 3 // back, as browsers number it
	if button == C.MOUSE_FORWARD {
		domButton = 4
	}
	script := fmt.Sprintf("window.dispatchEvent(new MouseEvent('mouseup', { button: %d, cancelable: true }))", domButton)
	// GTK calls this on the main thread, which ExecJS waits for.
	go mouseNavigationWindow.ExecJS(script)
}
