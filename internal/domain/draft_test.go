package domain

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestDraft(t *testing.T) {
	d, err := NewDraft("maker", RequestRegisterCorporate, "", json.RawMessage(`{"payload":{}}`), t0)
	noErr(t, err)
	next := json.RawMessage(`{"reason":"x"}`)
	wantErr(t, d.Update("other", 1, d.Type, "", next, t0), ErrDraftNotFound)
	noErr(t, d.Update("maker", 1, d.Type, "", next, t0))
	wantErr(t, d.Update("maker", 1, d.Type, "", next, t0), ErrDraftOutdated)
	if d.Revision != 2 || string(d.Content) != string(next) {
		t.Errorf("draft = %+v", d)
	}

	for name, content := range map[string]string{
		"not json": "{", "array": "[]", "empty": "",
		"too large": `{"a":"` + string(bytes.Repeat([]byte("x"), maxDraftBytes)) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			_, err := NewDraft("maker", RequestRegisterCorporate, "", json.RawMessage(content), t0)
			wantErr(t, err, errField)
		})
	}
	_, err = NewDraft("maker", "OTHER", "", next, t0)
	wantErr(t, err, errField)
	_, err = NewDraft("maker", RequestUpdateProfile, "acme", next, t0)
	wantErr(t, err, errField)
}
