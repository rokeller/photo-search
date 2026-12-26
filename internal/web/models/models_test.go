package models

import (
	"encoding/json"
	"testing"
)

func TestIndexRequestJSON(t *testing.T) {
	timestamp := int64(1700000000)
	request := IndexRequest{
		Items: []*ItemToIndex{{
			Payload: ItemPayload{
				Path:      "/photos/example.jpg",
				Timestamp: &timestamp,
				Exif:      map[string]any{"Make": "Camera Co"},
			},
			Vector: []float32{0.25, -0.5},
		}},
	}

	data, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}

	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal request JSON: %v", err)
	}

	items, ok := decoded["items"].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("items = %#v, want one item", decoded["items"])
	}
	item, ok := items[0].(map[string]any)
	if !ok {
		t.Fatalf("item = %#v, want object", items[0])
	}
	payload, ok := item["p"].(map[string]any)
	if !ok || payload["path"] != "/photos/example.jpg" || payload["timestamp"] != float64(timestamp) {
		t.Fatalf("payload = %#v, want path and timestamp", item["p"])
	}
	if item["v"] == nil || payload["exif"] == nil {
		t.Fatalf("JSON is missing vector or EXIF fields: %#v", item)
	}
}

func TestPublicModelJSONFields(t *testing.T) {
	limit := uint(12)
	notBefore := int64(1700000000)
	request := SearchPhotosRequest{
		Query: "mountain",
		PhotosRequestBase: PhotosRequestBase{
			Limit: &limit,
			Filter: &PhotoFilter{
				NotBefore: &notBefore,
			},
		},
	}

	data, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("marshal search request: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal search request JSON: %v", err)
	}
	if decoded["query"] != "mountain" || decoded["limit"] != float64(limit) {
		t.Fatalf("search request JSON = %#v", decoded)
	}
	filter, ok := decoded["filter"].(map[string]any)
	if !ok || filter["notBefore"] != float64(notBefore) {
		t.Fatalf("filter JSON = %#v", decoded["filter"])
	}

	response, err := json.Marshal(PhotoResultsResponse{
		Items: []*PhotoResultItem{{Id: "photo-id", Path: "/photos/example.jpg"}},
	})
	if err != nil {
		t.Fatalf("marshal photo results: %v", err)
	}
	if got, want := string(response), `{"items":[{"id":"photo-id","path":"/photos/example.jpg"}]}`; got != want {
		t.Fatalf("photo results JSON = %s, want %s", got, want)
	}
}
