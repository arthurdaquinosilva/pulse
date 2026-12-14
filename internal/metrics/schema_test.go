package metrics

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

// jsonFields lists every field of the JSON output as a dotted path, with its
// Go type. Arrays are transparent: a process's pid is snapshot.processes.pid.
func jsonFields() map[string]reflect.Type {
	out := map[string]reflect.Type{}
	var walk func(prefix string, ty reflect.Type)
	walk = func(prefix string, ty reflect.Type) {
		for ty.Kind() == reflect.Pointer || ty.Kind() == reflect.Slice || ty.Kind() == reflect.Array {
			ty = ty.Elem()
		}
		if ty.Kind() != reflect.Struct || ty == reflect.TypeOf(time.Time{}) {
			return
		}
		for i := 0; i < ty.NumField(); i++ {
			f := ty.Field(i)
			name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
			out[prefix+name] = f.Type
			walk(prefix+name+".", f.Type)
		}
	}
	walk("", reflect.TypeOf(Document{}))
	return out
}

// Every field follows the naming convention in docs/json.md, so the unit can
// be read off the name. A failure here means a new field needs a suffix.
func TestJSONNaming(t *testing.T) {
	snake := regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)
	// Unitless numbers: counts and dimensionless ratios with a fixed meaning.
	unitless := map[string]bool{
		"schema": true, "ipc": true, "lifetime_ipc": true, "load_avg": true,
		"instructions": true, "cycles": true, "faults": true, "pageins": true,
		"ctx_switches": true, "syscalls": true, "sensors": true,
	}
	units := []string{"_bytes", "_ps", "_ns", "_ms", "_ratio", "_percent", "_watts", "_cores", "_mhz", "_celsius", "_rpm"}
	for path, ty := range jsonFields() {
		name := path[strings.LastIndex(path, ".")+1:]
		if name == "" || !snake.MatchString(name) {
			t.Errorf("%s: not a snake_case JSON name (missing json tag?)", path)
			continue
		}
		for ty.Kind() == reflect.Slice || ty.Kind() == reflect.Array {
			ty = ty.Elem()
		}
		hasUnit := false
		for _, u := range units {
			hasUnit = hasUnit || strings.HasSuffix("_"+name, u)
		}
		switch ty.Kind() {
		case reflect.Float64:
			if !hasUnit && !unitless[name] {
				t.Errorf("%s: a number needs a unit suffix (%s)", path, strings.Join(units, " "))
			}
		case reflect.Uint64:
			if !hasUnit && !unitless[name] {
				t.Errorf("%s: a 64-bit quantity needs a unit suffix, usually _bytes", path)
			}
		case reflect.Int64: // time.Duration
			if !strings.HasSuffix(name, "_ns") {
				t.Errorf("%s: durations end in _ns", path)
			}
		case reflect.Struct:
			if ty == reflect.TypeOf(time.Time{}) && name != "time" && !strings.HasSuffix(name, "_time") {
				t.Errorf("%s: timestamps end in _time", path)
			}
		}
	}
}

// docs/json.md is the reference users read; it must name every field, and
// nothing that no longer exists.
func TestJSONDocumented(t *testing.T) {
	doc, err := os.ReadFile(filepath.Join("..", "..", "docs", "json.md"))
	if err != nil {
		t.Fatal(err)
	}
	documented := map[string]bool{}
	for _, m := range regexp.MustCompile("`((?:system|snapshot|schema|pulse)[a-z0-9_.]*)`").FindAllStringSubmatch(string(doc), -1) {
		documented[m[1]] = true
	}
	fields := jsonFields()
	for path := range fields {
		if !documented[path] {
			t.Errorf("docs/json.md does not document %s", path)
		}
	}
	for path := range documented {
		if _, ok := fields[path]; !ok && strings.Contains(path, ".") || path == "" {
			t.Errorf("docs/json.md documents %s, which does not exist", path)
		}
	}
}
