package whatsapp

import (
	"context"
	"fmt"
	"os"

	"github.com/mdp/qrterminal/v3"
	"go.mau.fi/whatsmeow"
)

// connectWithQR connects the client. If not logged in, prints a QR code to
// the terminal and waits for the user to scan it.
func connectWithQR(wac *whatsmeow.Client) error {
	if wac.Store.ID == nil {
		// Not logged in — need QR auth.
		qrChan, err := wac.GetQRChannel(context.Background())
		if err != nil {
			return fmt.Errorf("get qr channel: %w", err)
		}
		if err := wac.Connect(); err != nil {
			return fmt.Errorf("connect: %w", err)
		}
		for evt := range qrChan {
			switch evt {
			case whatsmeow.QRChannelSuccess:
				fmt.Println("QR scanned successfully!")
				return nil
			case whatsmeow.QRChannelTimeout:
				return fmt.Errorf("QR code timed out")
			default:
				fmt.Println("Scan this QR code with WhatsApp:")
				qrterminal.GenerateHalfBlock(evt.Code, qrterminal.L, os.Stdout)
			}
		}
		return nil
	}

	// Already logged in — just connect.
	return wac.Connect()
}
