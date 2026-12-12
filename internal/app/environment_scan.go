package app

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"strings"

	"github.com/egoist/mygo"
	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	"github.com/tk103331/roam/internal/client"
	"github.com/tk103331/roam/internal/i18n"
)

// scanEnvironmentQR loads a pairing link from an image chosen by the user.
func (s *Session) scanEnvironmentQR() {
	if s.pairingImageBusy || s.connecting {
		return
	}
	s.connErr = ""
	if jsRuntime {
		s.connErr = i18n.T("This platform has no camera. Enter the pairing link instead.")
		return
	}
	s.pairingImageBusy = true
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent: s.win,
			Title:  i18n.T("Choose a pairing QR code"),
		})
		var link string
		if err == nil && len(paths) > 0 {
			var data []byte
			data, err = os.ReadFile(paths[0])
			if err == nil {
				link, err = pairingLinkFromQRImage(data)
			}
		}
		s.post(func() {
			s.pairingImageBusy = false
			if err != nil {
				s.connErr = err.Error()
				return
			}
			if link != "" {
				s.token = link
				s.serverURL, _, _ = client.ParsePairing(link)
			}
		})
	}()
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
	link := strings.TrimSpace(result.GetText())
	link = strings.TrimPrefix(link, "#")
	if address, token, ok := client.ParsePairing(link); ok && address != "" && token != "" {
		return link, nil
	}
	return "", errors.New(i18n.T("This is not a Roam pairing QR code."))
}
