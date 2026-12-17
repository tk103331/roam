// Package camera opens a live QR scanner on Android through the
// zxing-android-embedded CaptureActivity. iOS and computers use the MyGo
// image picker and file dialogs with Go decoding.
package camera

import (
	"context"
	"strings"

	"github.com/egoist/mygo"
)

// Scan opens the native QR scanner and returns the decoded text, or ""
// when the user backs out. The scanner owns its camera permission request
// and reports a refusal as a PermissionDenied native error.
func Scan(ctx context.Context, prompt string) (string, error) {
	var r struct {
		Text string `json:"text"`
	}
	err := mygo.Native("roamqr").Call(ctx, "scan", map[string]string{"prompt": prompt}, &r)
	return strings.TrimSpace(r.Text), err
}
