package core

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestV130Subscription503RetryAndAuthorQuotaBarsLimit3(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if n == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("temporary 503"))
			return
		}
		w.Header().Set("profile-title", "DemoSub")
		w.Header().Set("subscription-userinfo", "upload=0; download=488552529920; total=0; expire=1900000000")
		w.Header().Set("traffic-bar-title", "base64:"+base64.StdEncoding.EncodeToString([]byte("Основной")))
		w.Header().Set("traffic-bar-2", "LTE|75MB|15GB")
		ann := "Игровой: 2.5 ГБ / 50 ГБ\nДополнительный4: 1 ГБ / 10 ГБ\nЕсли локации недоступны, обновите подписку."
		w.Header().Set("announce", "base64:"+base64.StdEncoding.EncodeToString([]byte(ann)))
		_, _ = w.Write([]byte("vless://11111111-2222-3333-4444-555555555551@198.51.100.11:443?security=tls&sni=example.com#Node-1\n"))
	}))
	defer srv.Close()

	sub, profs, err := FetchSubscription(srv.URL+"/sub", FetchOptions{
		SendHWID: true,
		HWID:     "abcdef0123456789abcdef0123456789",
	})
	if err != nil {
		t.Fatalf("FetchSubscription should recover from transient 503, got err=%v", err)
	}
	if attempts.Load() < 2 {
		t.Fatalf("expected retry after 503, attempts=%d", attempts.Load())
	}
	if len(profs) != 1 {
		t.Fatalf("expected 1 profile, got %d", len(profs))
	}
	if len(sub.QuotaBars) != MaxSubscriptionQuotaBars {
		t.Fatalf("expected capped %d quota bars, got %d: %+v", MaxSubscriptionQuotaBars, len(sub.QuotaBars), sub.QuotaBars)
	}
	if sub.QuotaBars[0].Label != "Основной" || !sub.QuotaBars[0].Unlimited {
		t.Fatalf("unexpected bar 1: %+v", sub.QuotaBars[0])
	}
	if sub.QuotaBars[1].Label != "LTE" || sub.QuotaBars[1].Kind != "lte" || sub.QuotaBars[1].Unlimited {
		t.Fatalf("unexpected bar 2 (LTE): %+v", sub.QuotaBars[1])
	}
	if sub.QuotaBars[2].Label != "Игровой" || sub.QuotaBars[2].TotalBytes <= 0 {
		t.Fatalf("unexpected bar 3 (promoted from description): %+v", sub.QuotaBars[2])
	}
}
