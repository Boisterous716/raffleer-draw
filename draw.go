// Package draw provides a verifiable raffle draw backed by the random.org
// Signed API (https://api.random.org/json-rpc/4/invoke).
//
// random.org generates true random numbers from atmospheric noise and
// cryptographically signs every result. The signed response can be
// independently verified by anyone at https://random.org/verify — no trust
// in this code or the raffle host is required.
//
// # How to verify a draw
//
//  1. Visit https://random.org/verify
//  2. Paste the "random" object and "signature" that were published when
//     winners were drawn.
//  3. random.org will confirm the numbers are authentic and unmodified.
//
// This package uses only the Go standard library.
package draw

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

const defaultAPIURL = "https://api.random.org/json-rpc/4/invoke"

// Verify calls the random.org verifySignedRandom method to confirm that a
// previously drawn Result is authentic and unmodified. Returns nil if valid.
// This is called automatically by Draw and DrawWithURL before returning.
func Verify(r *Result) error {
	return VerifyWithURL(defaultAPIURL, r)
}

// VerifyWithURL is like [Verify] but uses a custom endpoint. Intended for testing.
func VerifyWithURL(url string, r *Result) error {
	reqBody := map[string]any{
		"jsonrpc": "2.0",
		"method":  "verifySignedRandom",
		"params": map[string]any{
			"random":    r.Random,
			"signature": r.Signature,
		},
		"id": 1,
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return fmt.Errorf("draw: verify marshal: %w", err)
	}

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Post(url, "application/json", bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("draw: verify request failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("draw: verify read response: %w", err)
	}

	var rpcResp struct {
		Result *struct {
			Authenticity bool `json:"authenticity"`
		} `json:"result"`
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &rpcResp); err != nil {
		return fmt.Errorf("draw: verify parse response: %w", err)
	}
	if rpcResp.Error != nil {
		return fmt.Errorf("draw: verify error %d: %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}
	if rpcResp.Result == nil || !rpcResp.Result.Authenticity {
		return errors.New("draw: random.org could not verify the signature — result may be tampered")
	}
	return nil
}

// Result holds the winning spot numbers and the signed proof from random.org.
// Store Random and Signature alongside the raffle record and publish them
// publicly so participants can verify the draw at https://random.org/verify.
type Result struct {
	// Winners contains the winning spot numbers in draw order.
	// Index 0 is first place, index 1 is second place, and so on.
	Winners []int

	// Random is the raw "random" object returned by random.org.
	// It includes the input parameters, the drawn numbers, and a timestamp.
	Random json.RawMessage

	// Signature is random.org's cryptographic signature over Random.
	// Together, Random + Signature can be submitted to random.org/verify.
	Signature string
}

// Draw calls the random.org Signed API to select winnerCount unique spot
// numbers from the range [1..totalSpots]. Winners are returned in draw order:
// index 0 is first place, index 1 is second place, and so on.
//
// apiKey is a random.org API key (https://api.random.org/api-keys).
//
// The returned [Result] contains the winners alongside the signed proof from
// random.org. Publish Result.Random and Result.Signature so participants can
// verify the draw independently at https://random.org/verify.
func Draw(apiKey string, totalSpots int, winnerCount int) (*Result, error) {
	return DrawWithURL(defaultAPIURL, apiKey, totalSpots, winnerCount)
}

// DrawWithURL is like [Draw] but sends the request to the given url instead
// of the default random.org endpoint. Intended for testing.
func DrawWithURL(url, apiKey string, totalSpots int, winnerCount int) (*Result, error) {
	if totalSpots <= 0 {
		return nil, errors.New("draw: totalSpots must be greater than zero")
	}
	if winnerCount <= 0 {
		return nil, errors.New("draw: winnerCount must be greater than zero")
	}
	if winnerCount > totalSpots {
		return nil, errors.New("draw: winnerCount cannot exceed totalSpots")
	}
	if apiKey == "" {
		return nil, errors.New("draw: apiKey must not be empty")
	}

	reqBody := map[string]any{
		"jsonrpc": "2.0",
		"method":  "generateSignedIntegers",
		"params": map[string]any{
			"apiKey":      apiKey,
			"n":           winnerCount,
			"min":         1,
			"max":         totalSpots,
			"replacement": false,
		},
		"id": 1,
	}

	payload, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("draw: failed to marshal request: %w", err)
	}

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Post(url, "application/json", bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("draw: request to random.org failed: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("draw: failed to read response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("draw: random.org returned status %d: %s", resp.StatusCode, body)
	}

	var rpcResp struct {
		Result *struct {
			Random    json.RawMessage `json:"random"`
			Signature string          `json:"signature"`
		} `json:"result"`
		Error *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &rpcResp); err != nil {
		return nil, fmt.Errorf("draw: failed to parse response: %w", err)
	}

	if rpcResp.Error != nil {
		return nil, fmt.Errorf("draw: random.org error %d: %s", rpcResp.Error.Code, rpcResp.Error.Message)
	}
	if rpcResp.Result == nil {
		return nil, errors.New("draw: random.org returned empty result")
	}

	var randomObj struct {
		Data []int `json:"data"`
	}
	if err := json.Unmarshal(rpcResp.Result.Random, &randomObj); err != nil {
		return nil, fmt.Errorf("draw: failed to parse random object: %w", err)
	}
	if len(randomObj.Data) != winnerCount {
		return nil, fmt.Errorf("draw: expected %d winners, got %d", winnerCount, len(randomObj.Data))
	}

	return &Result{
		Winners:   randomObj.Data,
		Random:    rpcResp.Result.Random,
		Signature: rpcResp.Result.Signature,
	}, nil
}
