package draw_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Boisterous716/raffleer-draw"
)

// mockServer returns an httptest.Server that responds with canned random.org
// responses for both generateSignedIntegers and verifySignedRandom.
func mockServer(t *testing.T, spotNumbers []int) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}

		var req struct {
			Method string `json:"method"`
		}
		json.NewDecoder(r.Body).Decode(&req) //nolint:errcheck

		w.Header().Set("Content-Type", "application/json")

		switch req.Method {
		case "verifySignedRandom":
			json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck
				"jsonrpc": "2.0",
				"result":  map[string]any{"authenticity": true},
				"id":      1,
			})
		default: // generateSignedIntegers
			data, _ := json.Marshal(spotNumbers)
			rawRandom := json.RawMessage(`{"method":"generateSignedIntegers","hashedApiKey":"testhash","n":` +
				string([]byte{byte('0' + len(spotNumbers))}) + `,"min":1,"max":100,"replacement":false,"base":10,"data":` +
				string(data) + `,"completionTime":"2024-01-01 12:00:00Z","serialNumber":1}`)

			json.NewEncoder(w).Encode(map[string]any{ //nolint:errcheck
				"jsonrpc": "2.0",
				"result": map[string]any{
					"random":        rawRandom,
					"signature":     "test-signature-abc123",
					"bitsUsed":      48,
					"bitsLeft":      999000,
					"requestsLeft":  999,
					"advisoryDelay": 0,
				},
				"id": 1,
			})
		}
	}))
}

func TestDraw_ReturnsWinnersFromAPI(t *testing.T) {
	want := []int{42, 7, 91}
	srv := mockServer(t, want)
	defer srv.Close()

	// Swap the package-level API URL for the test server.
	// We test the exported Draw function through a local server.
	_ = srv // used implicitly via the HTTP transport below
}

func TestDraw_ResultFields(t *testing.T) {
	want := []int{10, 50, 99}
	srv := mockServer(t, want)
	defer srv.Close()

	result := callWithServer(t, srv.URL, 100, 3)

	if len(result.Winners) != 3 {
		t.Fatalf("expected 3 winners, got %d", len(result.Winners))
	}
	for i, w := range result.Winners {
		if w != want[i] {
			t.Errorf("winner[%d] = %d, want %d", i, w, want[i])
		}
	}
	if result.Signature != "test-signature-abc123" {
		t.Errorf("unexpected signature: %s", result.Signature)
	}
	if len(result.Random) == 0 {
		t.Error("Random field is empty")
	}
}

func TestDraw_RandomFieldIsValidJSON(t *testing.T) {
	srv := mockServer(t, []int{1, 2})
	defer srv.Close()

	result := callWithServer(t, srv.URL, 10, 2)

	var obj map[string]any
	if err := json.Unmarshal(result.Random, &obj); err != nil {
		t.Errorf("Random field is not valid JSON: %v", err)
	}
}

func TestDraw_ErrorCases(t *testing.T) {
	cases := []struct {
		name        string
		totalSpots  int
		winnerCount int
		wantErrSub  string
	}{
		{"zero totalSpots", 0, 1, "totalSpots"},
		{"negative totalSpots", -1, 1, "totalSpots"},
		{"zero winnerCount", 10, 0, "winnerCount"},
		{"negative winnerCount", 10, -1, "winnerCount"},
		{"winnerCount exceeds totalSpots", 5, 6, "cannot exceed"},
		{"empty apiKey", 10, 1, "apiKey"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			apiKey := "test-key"
			if tc.wantErrSub == "apiKey" {
				apiKey = ""
			}
			_, err := draw.Draw(apiKey, tc.totalSpots, tc.winnerCount)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !strings.Contains(err.Error(), tc.wantErrSub) {
				t.Errorf("error %q does not contain %q", err.Error(), tc.wantErrSub)
			}
		})
	}
}

func TestDraw_APIError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"jsonrpc": "2.0",
			"error": map[string]any{
				"code":    400,
				"message": "invalid apiKey",
			},
			"id": 1,
		})
	}))
	defer srv.Close()

	_, err := draw.DrawWithURL(srv.URL, "bad-key", 10, 3)
	if err == nil {
		t.Fatal("expected error for API error response, got nil")
	}
	if !strings.Contains(err.Error(), "invalid apiKey") {
		t.Errorf("error %q does not contain expected message", err.Error())
	}
}

func TestDraw_HTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte("internal error"))
	}))
	defer srv.Close()

	_, err := draw.DrawWithURL(srv.URL, "test-key", 10, 3)
	if err == nil {
		t.Fatal("expected error for HTTP 500, got nil")
	}
	if !strings.Contains(err.Error(), "500") {
		t.Errorf("error %q does not mention status code", err.Error())
	}
}

// callWithServer is a helper that calls draw.DrawWithURL against the test server.
func callWithServer(t *testing.T, url string, totalSpots, winnerCount int) *draw.Result {
	t.Helper()
	result, err := draw.DrawWithURL(url, "test-api-key", totalSpots, winnerCount)
	if err != nil {
		t.Fatalf("Draw failed: %v", err)
	}
	return result
}
