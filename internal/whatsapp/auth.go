package whatsapp

import (
	"context"
	"fmt"
	"os"

	"github.com/mdp/qrterminal/v3"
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
			switch evt.Event {
			case "success":
				// whatsmeow persists the device before emitting success; confirm it.
				if c.wac.Store.ID == nil {
					return fmt.Errorf("pairing reported success but no device was stored")
				}
				return nil
			case "code":
				fmt.Println("Scan this QR code with WhatsApp (Settings → Linked Devices → Link a Device):")
				qrterminal.GenerateHalfBlock(evt.Code, qrterminal.L, os.Stdout)
				select {
				case c.eventsCh <- QRCodeEvent{Code: evt.Code}:
				default:
				}
			case "timeout":
				return fmt.Errorf("QR code timed out")
			default:
				// err-client-outdated, err-scanned-without-multidevice, etc.
				if evt.Error != nil {
					return fmt.Errorf("pairing failed (%s): %w", evt.Event, evt.Error)
				}
				return fmt.Errorf("pairing failed: %s", evt.Event)
			}
		}
		// Channel closed without a success event: pairing did not complete.
		return fmt.Errorf("pairing did not complete (QR channel closed)")
	}
	return c.wac.Connect()
}
