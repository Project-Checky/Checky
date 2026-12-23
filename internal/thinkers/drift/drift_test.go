package drift

import (
	"testing"

	"github.com/Project-Checky/Checky/internal/thinker/thinkertest"
)

const (
	java           = "server/src/main/java/com/example/shop"
	invoiceService = java + "/billing/service/InvoiceService.java"
	notifier       = java + "/notifications/service/Notifier.java"
	orderResource  = java + "/orders/web/OrderResource.java"
)

func TestEveryThinkerWritesTheRecordedRound(t *testing.T) {
	t.Parallel()
	for _, th := range Thinkers() {
		t.Run(th.Manifest().ID, func(t *testing.T) {
			t.Parallel()
			thinkertest.Replay(t, th)
		})
	}
}
