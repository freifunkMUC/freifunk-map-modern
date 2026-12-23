package api

import (
	"net/http"
	"strings"

	"github.com/freifunkMUC/freifunk-map-modern/internal/config"
)

// SecurityHeaders sets the Content-Security-Policy and related headers.
// Scripts come from this origin only; inline styles are used by the front end.
// Images (tiles, device pictures) may come from any HTTPS host, and from HTTP
// if the configuration names such a URL. Framing is not restricted.
func SecurityHeaders(cfg *config.Config, next http.Handler) http.Handler {
	images := "'self' data: https:"
	urls := []string{cfg.DevicePictureURL}
	for _, l := range cfg.TileLayers {
		urls = append(urls, l.URL)
	}
	for _, u := range urls {
		// "//host" follows the page's scheme, which may be plain HTTP.
		if strings.HasPrefix(strings.ToLower(u), "http://") || strings.HasPrefix(u, "//") {
			images += " http:"
			break
		}
	}
	csp := "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src " + images +
		"; object-src 'none'; base-uri 'none'; form-action 'self'"

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", csp)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}
