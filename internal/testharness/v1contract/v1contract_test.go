package v1contract

import "testing"

func TestIncompatibilities(t *testing.T) {
	tests := []struct {
		name, v1, now string
		problems      int
	}{
		{"identical", `{"a":1,"b":[{"c":"x"}]}`, `{"a":1,"b":[{"c":"x"}]}`, 0},
		{"extra key is allowed", `{"a":1}`, `{"a":1,"provider":"hetzner"}`, 0},
		{"extra key inside an array item is allowed", `{"b":[{"c":"x"}]}`, `{"b":[{"c":"x","d":2}]}`, 0},
		{"missing key", `{"a":1,"b":2}`, `{"a":1}`, 1},
		{"changed value", `{"a":1}`, `{"a":2}`, 1},
		{"changed type", `{"a":"1"}`, `{"a":1}`, 1},
		{"null is not absent", `{"a":null}`, `{}`, 1},
		{"absent is not null the other way", `{"a":"x"}`, `{"a":null}`, 1},
		{"reordered array", `{"b":["x","y"]}`, `{"b":["y","x"]}`, 2},
		{"longer array", `{"b":["x"]}`, `{"b":["x","y"]}`, 1},
		{"shorter array", `{"b":["x","y"]}`, `{"b":["x"]}`, 1},
		{"object became array", `{"a":{}}`, `{"a":[]}`, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Incompatibilities([]byte(tt.v1), []byte(tt.now)); len(got) != tt.problems {
				t.Fatalf("%d problems, want %d: %v", len(got), tt.problems, got)
			}
		})
	}
}
