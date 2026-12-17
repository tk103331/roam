package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/imagepicker"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	"github.com/tk103331/roam/internal/client"
	"github.com/tk103331/roam/internal/i18n"
	"github.com/tk103331/roam/internal/native/camera"
)

// cameraQR reports whether this platform scans a pairing QR with the
// camera instead of importing a saved image.
func cameraQR() bool {
	return runtime.GOOS == "android" || runtime.GOOS == "ios"
}

// androidScanner reports whether the live ZXing scanner plugin is the
// camera path. iOS still uses the MyGo image picker and Go decoding.
func androidScanner() bool {
	return runtime.GOOS == "android"
}

// scanEnvironmentQR loads a pairing link from the live scanner on Android,
// from a camera photo on iOS and from an image chosen on computers.
func (s *Session) scanEnvironmentQR() {
	if s.pairingImageBusy || s.connecting {
		return
	}
	s.connErr = ""
	if jsRuntime {
		s.connErr = i18n.T("This platform has no camera. Enter the pairing link instead.")
		return
	}
	ctx := s.lifetime
	if ctx == nil {
		ctx = context.Background()
	}
	s.pairingImageBusy = true
	go func() {
		var link string
		var err error
		android := androidScanner()
		cameraFailed := false
		if android {
			link, err = camera.Scan(ctx, i18n.T("Scan the Roam pairing QR code"))
			if err != nil {
				cameraFailed = true
			} else if link != "" {
				link, err = pairingLinkFromQRText(link)
			}
		} else {
			var data []byte
			if cameraQR() {
				var path string
				path, err = imagepicker.Capture(ctx)
				if err != nil {
					cameraFailed = true
				} else if path != "" {
					data, err = os.ReadFile(path)
				}
			} else {
				var paths []string
				paths, err = mygo.Dialog.Open(mygo.OpenDialogOptions{
					Parent: s.win,
					Title:  i18n.T("Choose a pairing QR code"),
				})
				if err == nil && len(paths) > 0 {
					data, err = os.ReadFile(paths[0])
				}
			}
			if err == nil && len(data) > 0 {
				link, err = pairingLinkFromQRImage(data)
			}
		}
		s.post(func() {
			s.pairingImageBusy = false
			if err != nil {
				if cameraFailed {
					if android {
						s.connErr = scannerError(err)
					} else if errors.Is(err, errors.ErrUnsupported) {
						s.connErr = i18n.T("This device has no camera available. Enter the pairing link instead.")
					} else {
						s.connErr = i18n.T("Could not open the camera: ") + err.Error()
					}
					return
				}
				s.connErr = err.Error()
				return
			}
			if link != "" {
				s.token = link
				s.serverURL, _, _ = client.ParsePairing(link)
				// A scanned or chosen pairing link is already the user's
				// choice of environment: connect without another tap.
				s.connect(s.serverURL, s.token)
			}
		})
	}()
}

// scannerError turns the scanner plugin's failures into what the reader
// can act on.
func scannerError(err error) string {
	var nativeErr *mygo.NativeError
	if errors.As(err, &nativeErr) {
		switch nativeErr.Code {
		case "PermissionDenied":
			return i18n.T("Camera permission was denied. Allow camera access in system settings, or paste the pairing link.")
		case "Busy":
			return i18n.T("A scan is already open.")
		}
	}
	if errors.Is(err, errors.ErrUnsupported) {
		return i18n.T("This device has no camera available. Enter the pairing link instead.")
	}
	return i18n.T("Could not open the scanner: ") + err.Error()
}

// pairingLinkFromQRImage finds the first Roam pair link in a captured image.
func pairingLinkFromQRImage(data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New(i18n.T("The camera returned an empty image. Try again."))
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return "", errors.New(i18n.T("The captured image could not be read. Try again."))
	}
	bitmap, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return "", fmt.Errorf("Could not prepare the QR code: %w", err)
	}
	result, err := qrcode.NewQRCodeReader().DecodeWithoutHints(bitmap)
	if err != nil {
		return "", errors.New(i18n.T("No readable Roam pairing QR code found. Make sure the whole code is visible and try again."))
	}
	return pairingLinkFromQRText(result.GetText())
}

// pairingLinkFromQRText validates the text a camera scanned or a decoder
// read, and returns the pairing link it holds.
func pairingLinkFromQRText(raw string) (string, error) {
	link := strings.TrimSpace(raw)
	link = strings.TrimPrefix(link, "#")
	if address, token, ok := client.ParsePairing(link); ok && address != "" && token != "" {
		return link, nil
	}
	return "", errors.New(i18n.T("This is not a Roam pairing QR code."))
}
