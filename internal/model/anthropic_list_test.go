package model

import (
	"fmt"
	"testing"
)

// The fields are those of Anthropic's documentation of GET /v1/models.
func TestAnthropicModelList(t *testing.T) {
	infos, _, err := parseModelList([]byte(`{"data":[
		{"id":"a","type":"model","max_input_tokens":200000,"max_tokens":64000,"lifecycle":"active","capabilities":{"image_input":{"supported":false}}},
		{"id":"b","max_input_tokens":null,"max_tokens":null,"lifecycle":"deprecated"},
		{"id":"c","max_input_tokens":0,"lifecycle":null},
		{"id":"d","max_input_tokens":1000000,"lifecycle":"retired"},
		{"id":"e","max_input_tokens":"many","lifecycle":{"at":1}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for _, m := range infos {
		got += fmt.Sprint(m.ID, " ", m.ContextLength, " ", m.NoVision, "; ")
	}
	if want := "a 200000 true; b 0 false; c 0 false; e 0 false; "; got != want {
		t.Errorf("read %q, want %q", got, want)
	}
}
