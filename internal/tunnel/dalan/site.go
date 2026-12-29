package dalan

import (
	"io"
	"net/http"
)

const sitePage = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Welcome</title><style>body{font:16px/1.6 system-ui,sans-serif;max-width:40rem;margin:15vh auto;padding:0 1rem;color:#222}</style>
</head><body><h1>Welcome</h1><p>This site is being prepared. Please come back later.</p></body></html>
`

// serveSite is what anyone but the other end of the tunnel sees.
func serveSite(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, sitePage)
}
