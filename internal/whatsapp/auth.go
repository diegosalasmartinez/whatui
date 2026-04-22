package whatsapp

import (
	"context"
	"fmt"
	"os"

	"github.com/mdp/qrterminal/v3"
	"go.mau.fi/whatsmeow"
)

// connectWithQR connects the client. If not logged in, prints the QR code to
// stdout (visible via `make pair`) and also emits QRCodeEvents so a connected
// TUI can display it.
func (c *Client) connectWithQR() error {
	if c.wac.Store.ID == nil {
		qrChan, err := c.wac.GetQRChannel(context.Background())
		if err != nil {
			return fmt.Errorf("get qr channel: %w", err)
		}
		if err := c.wac.Connect(); err != nil {
			return fmt.Errorf("connect: %w", err)
		}
		for evt := range qrChan {
			switch evt {
			case whatsmeow.QRChannelSuccess:
				return nil
			case whatsmeow.QRChannelTimeout:
				return fmt.Errorf("QR code timed out")
			default:
				fmt.Println("Scan this QR code with WhatsApp (Settings → Linked Devices → Link a Device):")
				qrterminal.GenerateHalfBlock(evt.Code, qrterminal.L, os.Stdout)
				select {
				case c.eventsCh <- QRCodeEvent{Code: evt.Code}:
				default:
				}
			}
		}
		return nil
	}
	return c.wac.Connect()
}
