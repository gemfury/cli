package testutil

import (
	"github.com/gemfury/cli/api"
	"github.com/tomnomnom/linkheader"

	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const loginResponse = `{
			"token": "token-abc-123",
			"user": {
				"id": "acct_ace",
				"email": "u@example.com",
				"username": "test-user"
			}
		}`

func APIServer(t *testing.T, method, path, resp string, code int) *httptest.Server {
	t.Helper()
	return APIServerCustom(t, func(mux *http.ServeMux) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			t.Logf("API Request: %s %s", r.Method, r.URL.String())

			if r.Method != method {
				w.WriteHeader(http.StatusNotImplemented)
				return
			}

			w.WriteHeader(code)
			w.Write([]byte(resp))
		})
	})
}

// Allow responses to be paginated forward. Page param is just a string of "p" characters to
// simplify implementation (without parsing), and prevent parsing page number as an integer
func APIServerPaginated(t *testing.T, method, path string, resps []string, code int) *httptest.Server {
	t.Helper()
	return APIServerCustom(t, func(mux *http.ServeMux) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			t.Logf("API Request: %s %s", r.Method, r.URL.String())

			if r.Method != method {
				w.WriteHeader(http.StatusNotImplemented)
				return
			}

			// Page from JSON body or query
			APIPaginatedResponse(t, w, r, resps, code)
		})
	})
}

func APIPaginatedResponse(t *testing.T, w http.ResponseWriter, r *http.Request, resps []string, code int) {
	t.Helper()
	// Page from JSON body or query
	pageReq := api.PaginationRequest{}
	page := len(r.URL.Query().Get("page"))
	if err := json.NewDecoder(r.Body).Decode(&pageReq); err == nil && pageReq.Page != "" {
		page = len(pageReq.Page)
	}

	// Out of bounds empty response
	if page > len(resps) {
		w.WriteHeader(code)
		w.Write([]byte("[]"))
		return
	}

	// Populate "Link" header
	if page < len(resps)-1 {
		newURL := *r.URL // Copy incoming URL
		newURL.Scheme, newURL.Host = "", ""

		query := newURL.Query()
		query.Set("page", strings.Repeat("p", page+1))
		newURL.RawQuery = query.Encode()
		linkStr := linkheader.Links{
			{URL: newURL.String(), Rel: "next"},
		}.String()

		t.Logf("Next page Link: %s", linkStr)
		w.Header().Set("Link", linkStr)
	}

	w.WriteHeader(code)
	w.Write([]byte(resps[page]))
}

// APIServerCustom starts a test server that is closed at the end of the test
func APIServerCustom(t *testing.T, custom func(*http.ServeMux)) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(apiMux(t, custom))
	t.Cleanup(server.Close)
	return server
}

// APIServerCustomTLS is APIServerCustom over TLS, for an endpoint that must
// be https. Its certificate is for 127.0.0.1, the host of its URL, and is
// trusted by the transport of server.Client().
func APIServerCustomTLS(t *testing.T, custom func(*http.ServeMux)) *httptest.Server {
	t.Helper()
	server := httptest.NewTLSServer(apiMux(t, custom))
	t.Cleanup(server.Close)
	return server
}

// APIServerCustomHTTP2 is APIServerCustomTLS that also serves HTTP/2, as
// the transport of server.Client() then requests
func APIServerCustomHTTP2(t *testing.T, custom func(*http.ServeMux)) *httptest.Server {
	t.Helper()
	server := httptest.NewUnstartedServer(apiMux(t, custom))
	server.EnableHTTP2 = true
	server.StartTLS()
	t.Cleanup(server.Close)
	return server
}

// apiMux is the handler of a test server: the custom handlers, then the
// defaults for login and for any request that nothing else handles
func apiMux(t *testing.T, custom func(*http.ServeMux)) *http.ServeMux {
	t.Helper()
	h := http.NewServeMux()

	// Add custom path handlers
	custom(h)

	// Default handler for browser auth
	if !hasHandlerFor(h, "POST", "/cli/auth") {
		h.HandleFunc("/cli/auth", func(w http.ResponseWriter, r *http.Request) {
			if m := r.Method; m == "POST" {
				w.Write([]byte(`{
  				  "browser_url": "https://gemfury.com",
  				  "cli_url": "/cli/auth?wait=true",
  				  "token": "xyz-123"
  			  }`))
			} else if m == "GET" {
				if a := r.Header.Get("Authorization"); a != "Bearer xyz-123" {
					t.Errorf("Incorrect Authorization: %q", a)
				}
				w.Write([]byte(`{
  				  "user": { "email" : "u@example.com" },
  				  "token": "token-abc-123"
  			  }`))
			} else {
				t.Errorf("Incorrect method: %q", m)
			}
		})
	}

	// Default handler for interactive auth
	h.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			w.WriteHeader(http.StatusNotImplemented)
			return
		}
		w.Write([]byte(loginResponse))
	})

	// Check if mux has a handler for "/"
	if !hasHandlerFor(h, "GET", "/") {
		h.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
			t.Errorf("Unexpected: %s %s", r.Method, r.URL.String())
			http.NotFound(w, r)
		})
	}

	return h
}

func hasHandlerFor(h *http.ServeMux, method, path string) bool {
	_, pattern := h.Handler(httptest.NewRequest(method, path, nil))
	return pattern != ""
}
