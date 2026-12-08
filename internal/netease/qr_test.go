package netease

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestQRMatrix(t *testing.T) {
	url := QRURL("12345678-1234-1234-1234-1234567890ab")
	m, err := QRMatrix(url)
	if err != nil {
		t.Fatal(err)
	}
	// Version 4 (33x33) holds up to 80 bytes; URL is 68 bytes.
	if len(m) != 33 || len(m[0]) != 33 {
		t.Fatalf("size = %dx%d, want 33x33", len(m), len(m[0]))
	}
	// Top-left finder corners and center must be dark.
	if !m[0][0] || !m[0][6] || !m[6][0] || !m[3][3] {
		t.Fatal("missing top-left finder pattern")
	}
	if m[1][1] || m[7][0] {
		t.Fatal("finder separator or ring wrong")
	}
}

func TestQRCheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/weapi/login/qrcode/unikey":
			_, _ = w.Write([]byte(`{"code":200,"unikey":"abc-123"}`))
		case "/weapi/login/qrcode/client/login":
			http.SetCookie(w, &http.Cookie{Name: CookieName, Value: "tok-999"})
			_, _ = w.Write([]byte(`{"code":803}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()

	c := New()
	c.BaseURL = srv.URL
	key, err := c.QRKey(context.Background())
	if err != nil || key != "abc-123" {
		t.Fatalf("QRKey = (%q, %v)", key, err)
	}
	st, musicU, err := c.QRCheck(context.Background(), key)
	if err != nil || st != QRSigned || musicU != "tok-999" {
		t.Fatalf("QRCheck = (%v, %q, %v)", st, musicU, err)
	}
}
