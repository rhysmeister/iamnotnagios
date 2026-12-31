package web

import (
	"encoding/json"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/iann/iann/internal/engine"
	"github.com/iann/iann/internal/status"
)

// Every State field is either sent live or listed as static: a new field
// cannot be forgotten by the update stream.
func TestLiveStateCoversState(t *testing.T) {
	live := map[string]bool{}
	lt := reflect.TypeOf(liveState{})
	for i := 0; i < lt.NumField(); i++ {
		live[strings.Split(lt.Field(i).Tag.Get("json"), ",")[0]] = true
	}
	static := map[string]bool{}
	for _, f := range staticStateFields {
		static[f] = true
	}
	st := reflect.TypeOf(engine.State{})
	for i := 0; i < st.NumField(); i++ {
		f := st.Field(i)
		name := strings.Split(f.Tag.Get("json"), ",")[0]
		if !f.IsExported() || name == "-" {
			continue
		}
		if live[name] == static[name] {
			t.Errorf("State.%s (%s): put it in liveState or staticStateFields (exactly one)", f.Name, name)
		}
	}
	// Empty values are left out; static ones are never sent.
	b, _ := json.Marshal(toLive(engine.State{Key: "k", Name: "disk", Status: status.OK, LastCheck: time.Now()}))
	var m map[string]any
	json.Unmarshal(b, &m)
	for _, f := range []string{"ack_by", "ack_expires", "name", "comments"} {
		if _, ok := m[f]; ok {
			t.Errorf("%s sent: %v", f, m)
		}
	}
	if m["live"] != true || m["status"] != "OK" {
		t.Errorf("live: %v", m)
	}
	// The UI keeps the same static fields.
	js, err := os.ReadFile("static/app.js")
	if err != nil {
		t.Fatal(err)
	}
	mm := regexp.MustCompile(`const STATIC_STATE_FIELDS = \[([^\]]*)\]`).FindSubmatch(js)
	if mm == nil {
		t.Fatal("STATIC_STATE_FIELDS not found in app.js")
	}
	if got := strings.ReplaceAll(strings.ReplaceAll(string(mm[1]), "'", ""), " ", ""); got != strings.Join(staticStateFields, ",") {
		t.Errorf("app.js STATIC_STATE_FIELDS = %s\nlive.go staticStateFields = %s", got, strings.Join(staticStateFields, ","))
	}
}
