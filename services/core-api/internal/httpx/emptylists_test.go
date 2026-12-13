package httpx

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
)

type inner struct {
	Tags []string `json:"tags"`
}
type outer struct {
	Items []inner          `json:"items"`
	Sup   []string         `json:"suppressions"`
	Raw   json.RawMessage  `json:"raw,omitempty"`
	Ptr   *inner           `json:"ptr"`
	M     map[string][]int `json:"m"`
	Any   any              `json:"any"`
	hide  []string
}

func TestWriteJSONEmptyLists(t *testing.T) {
	cases := map[string]struct {
		in   any
		want string
	}{
		"top nil":   {[]inner(nil), "[]\n"},
		"nested":    {outer{Ptr: &inner{}, M: map[string][]int{"a": nil}, Any: inner{}}, `{"items":[],"suppressions":[],"ptr":{"tags":[]},"m":{"a":[]},"any":{"tags":[]}}` + "\n"},
		"map":       {map[string]any{"suppressions": []string(nil)}, `{"suppressions":[]}` + "\n"},
		"nil ptr":   {(*inner)(nil), "null\n"},
		"nil value": {nil, "null\n"},
	}
	for name, c := range cases {
		w := httptest.NewRecorder()
		WriteJSON(w, 200, c.in)
		if got := w.Body.String(); got != c.want {
			t.Errorf("%s: got %q want %q", name, got, c.want)
		}
	}
	// the caller's value is left alone
	o := outer{}
	WriteJSON(httptest.NewRecorder(), 200, &o)
	if o.Sup != nil {
		t.Error("caller value was changed")
	}
}
