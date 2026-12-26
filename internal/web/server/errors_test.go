package server

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestPhotoSearchError(t *testing.T) {
	err := EmbeddingServerUnavailable
	if got, want := err.Error(), "embedding server unavailable (code = embedding_server_unavailable, recoverable = true)"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}

	photoErr, ok := err.(*photoSearchError)
	if !ok {
		t.Fatalf("error has type %T, want *photoSearchError", err)
	}
	var output bytes.Buffer
	photoErr.WriteJson(&output)

	var response map[string]string
	if err := json.NewDecoder(&output).Decode(&response); err != nil {
		t.Fatalf("decode error JSON: %v", err)
	}
	if response["code"] != "embedding_server_unavailable" || response["message"] != "embedding server unavailable" {
		t.Fatalf("error JSON = %#v", response)
	}
}
