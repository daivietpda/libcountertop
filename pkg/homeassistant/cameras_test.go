package homeassistant

import (
	"encoding/json"
	"testing"
)

func TestParseCamerasKeepsNestIntegration(t *testing.T) {
	cameras, err := ParseCameras(json.RawMessage(`[
		{"id":"camera.front_door","name":"Front Door","features":2,"nest":true},
		{"id":"camera.generic","name":"Generic","features":2,"nest":false},
		{"id":"camera.legacy","name":"Legacy","features":2}
	]`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cameras) != 3 {
		t.Fatalf("got %d cameras, want 3", len(cameras))
	}
	for _, camera := range cameras {
		if want := camera.ID == "camera.front_door"; camera.Nest != want {
			t.Errorf("%s: Nest=%t, want %t", camera.ID, camera.Nest, want)
		}
	}
}
