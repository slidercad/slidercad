//go:build windows && !server

package desktop

import "testing"

func TestShouldSuppressInactiveSyntheticNCClick(t *testing.T) {
	const (
		winHwnd   = uintptr(0x1234)
		otherHwnd = uintptr(0x5678)
	)

	cases := []struct {
		name   string
		msg    uint32
		lParam uintptr
		hwnd   uintptr
		fgHwnd uintptr
		want   bool
	}{
		{
			name:   "inactive synthetic WM_NCLBUTTONDOWN",
			msg:    wmNCLButtonDown,
			lParam: 0,
			hwnd:   winHwnd,
			fgHwnd: otherHwnd,
			want:   true,
		},
		{
			name:   "active window synthetic WM_NCLBUTTONDOWN",
			msg:    wmNCLButtonDown,
			lParam: 0,
			hwnd:   winHwnd,
			fgHwnd: winHwnd,
			want:   false,
		},
		{
			name:   "real OS click has non-zero lParam",
			msg:    wmNCLButtonDown,
			lParam: 0x00100020,
			hwnd:   winHwnd,
			fgHwnd: otherHwnd,
			want:   false,
		},
		{
			name:   "other message",
			msg:    0x0020, // WM_SETCURSOR
			lParam: 0,
			hwnd:   winHwnd,
			fgHwnd: otherHwnd,
			want:   false,
		},
		{
			name:   "zero hwnd",
			msg:    wmNCLButtonDown,
			lParam: 0,
			hwnd:   0,
			fgHwnd: otherHwnd,
			want:   false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := shouldSuppressInactiveSyntheticNCClick(tc.msg, tc.lParam, tc.hwnd, tc.fgHwnd)
			if got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
