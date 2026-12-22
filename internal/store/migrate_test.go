package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// records is a store's content: a thread, its view, a project and a host
// change record.
var records = map[string][][2]string{
	"threads":  {{"t_1", `{"id":"t_1","title":"One","cwd":"/w/app","createdAt":"2026-12-01T09:00:00Z","updatedAt":"2026-12-01T09:00:00Z"}`}},
	"views":    {{"owner/t_1", `{"user":"owner","entity":"t_1","seenAt":"2026-12-01T10:00:00Z"}`}},
	"projects": {{"p_app", `{"id":"p_app","name":"app","color":"teal","icon":{"kind":"monogram"},"folder":"/w/app"}`}},
	"changes":  {{"r_open", `{"id":"r_open","key":"git:example.com/acme/app#wip","kind":"code","title":"wip","branch":"wip","phase":"working","phaseBy":"observed","updatedAt":"2026-12-01T11:00:00Z"}`}},
}

// writeRaw makes a database at path with the schema and rows, as an older
// build left it: no migration runs.
func writeRaw(t *testing.T, path string, rows map[string][][2]string, kv map[string]string) {
	t.Helper()
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(schema); err != nil {
		t.Fatal(err)
	}
	for table, rs := range rows {
		for _, r := range rs {
			q := `INSERT INTO ` + table + `(id,data) VALUES(?,?)`
			args := []any{r[0], r[1]}
			if table == "views" {
				user, entity, _ := strings.Cut(r[0], "/")
				q, args = `INSERT INTO views(user,entity,data) VALUES(?,?,?)`, []any{user, entity, r[1]}
			}
			if _, err := db.Exec(q, args...); err != nil {
				t.Fatal(err)
			}
		}
	}
	for k, v := range kv {
		if _, err := db.Exec(`INSERT INTO kv(k,v) VALUES(?,?)`, k, v); err != nil {
			t.Fatal(err)
		}
	}
}

func version(t *testing.T, s *Store) int {
	t.Helper()
	v, err := schemaVersion(s.db)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// V0.store-squash: a new store starts at BaseVersion.
func TestOpenNewStoreIsCurrent(t *testing.T) {
	s, _ := open(t)
	if v := version(t, s); v != SchemaVersion() || v < BaseVersion {
		t.Fatalf("schema version %d", v)
	}
}

// V0.store-squash: a store below BaseVersion, or one with records and no
// version, is refused at open with the build that migrates it, and left as
// it was.
func TestOpenRefusesOlderStore(t *testing.T) {
	for _, kv := range []map[string]string{nil, {SchemaKey: "3"}} {
		path := filepath.Join(t.TempDir(), "fyr.db")
		writeRaw(t, path, records, kv)
		_, err := Open(path)
		if err == nil || !strings.Contains(err.Error(), UpgradeThrough) {
			t.Fatalf("open %v: %v", kv, err)
		}
		db, _ := sql.Open("sqlite", dsn(path))
		v, err := schemaVersion(db)
		var n int
		db.QueryRow(`SELECT COUNT(*) FROM threads`).Scan(&n)
		db.Close()
		if want, _ := strconv.Atoi(kv[SchemaKey]); err != nil || v != want || n != 1 {
			t.Fatalf("a refused store changed: version %d (%v), %d threads", v, err, n)
		}
	}
}

// A store at BaseVersion opens as it is.
func TestOpenBaseStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fyr.db")
	writeRaw(t, path, records, map[string]string{SchemaKey: strconv.Itoa(BaseVersion)})
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v := version(t, s); v != SchemaVersion() {
		t.Fatalf("version %d", v)
	}
	if ts, _ := s.Threads(); len(ts) != 1 || ts[0].Title != "One" {
		t.Fatalf("threads %+v", ts)
	}
}

// A migration that fails leaves the version it started from and nothing it
// wrote; the next open runs it again, and the one after does not.
func TestFailedMigrationKeepsVersion(t *testing.T) {
	saved := migrations
	t.Cleanup(func() { migrations = saved })
	runs := 0
	migrations = append(slices.Clone(saved), migration{"probe", func(tx *sql.Tx, _ time.Time) error {
		runs++
		if _, err := tx.Exec(`INSERT INTO kv(k,v) VALUES('probe',?)`, strconv.Itoa(runs)); err != nil {
			return err
		}
		if runs == 1 {
			return errors.New("crashed")
		}
		return nil
	}})
	path := filepath.Join(t.TempDir(), "fyr.db")
	writeRaw(t, path, records, map[string]string{SchemaKey: strconv.Itoa(BaseVersion)})
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "crashed") {
		t.Fatalf("open: %v", err)
	}
	db, _ := sql.Open("sqlite", dsn(path))
	v, _ := schemaVersion(db)
	var probe string
	db.QueryRow(`SELECT v FROM kv WHERE k='probe'`).Scan(&probe)
	db.Close()
	if v != BaseVersion+len(saved) || probe != "" {
		t.Fatalf("after the failed step: version %d, probe %q", v, probe)
	}
	for range 2 {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		if v := version(t, s); v != BaseVersion+len(saved)+1 {
			t.Fatalf("version %d", v)
		}
		s.Close()
	}
	if runs != 2 {
		t.Fatalf("the step ran %d times, want 2", runs)
	}
}

// A store a newer build migrated opens as it is (a rollback to this build)
// and keeps its version.
func TestOpenNewerStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fyr.db")
	newer := strconv.Itoa(SchemaVersion() + 3)
	writeRaw(t, path, records, map[string]string{SchemaKey: newer})
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v := version(t, s); v != SchemaVersion()+3 {
		t.Fatalf("version %d, want %s", v, newer)
	}
}

// V0.providers-one-form: schema 6 moves a project's top-level profile, model
// and effort into its providers, and leaves a project's own providers and
// every other key as they were.
func TestMigrateProjectProvidersOneForm(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fyr.db")
	rows := map[string][][2]string{"projects": {
		{"p_legacy", `{"id":"p_legacy","name":"a","color":"teal","icon":{"kind":"monogram"},"profile":"claude","model":"opus","effort":"high","quiet":[{"from":"19:00","to":"08:00"}]}`},
		{"p_profile", `{"id":"p_profile","name":"b","color":"teal","icon":{"kind":"monogram"},"profile":"codex"}`},
		{"p_synced", `{"id":"p_synced","name":"c","color":"teal","icon":{"kind":"monogram"},"profile":"pi","providers":{"primary":[{"profile":"pi"},{"profile":"claude"}],"strict":true}}`},
		{"p_model_only", `{"id":"p_model_only","name":"d","color":"teal","icon":{"kind":"monogram"},"model":"opus"}`},
		{"p_none", `{"id":"p_none","name":"e","color":"teal","icon":{"kind":"monogram"}}`},
	}}
	writeRaw(t, path, rows, map[string]string{SchemaKey: "5"})
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v := version(t, s); v < 6 {
		t.Fatalf("version %d", v)
	}
	want := map[string]string{
		"p_legacy":     `{"color":"teal","icon":{"kind":"monogram"},"id":"p_legacy","name":"a","providers":{"primary":[{"profile":"claude","model":"opus","effort":"high"}]},"quiet":[{"from":"19:00","to":"08:00"}]}`,
		"p_profile":    `{"color":"teal","icon":{"kind":"monogram"},"id":"p_profile","name":"b","providers":{"primary":[{"profile":"codex"}]}}`,
		"p_synced":     `{"color":"teal","icon":{"kind":"monogram"},"id":"p_synced","name":"c","providers":{"primary":[{"profile":"pi"},{"profile":"claude"}],"strict":true}}`,
		"p_model_only": `{"color":"teal","icon":{"kind":"monogram"},"id":"p_model_only","name":"d"}`,
		"p_none":       `{"id":"p_none","name":"e","color":"teal","icon":{"kind":"monogram"}}`,
	}
	for id, w := range want {
		var got string
		if err := s.db.QueryRow(`SELECT data FROM projects WHERE id=?`, id).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != w {
			t.Errorf("%s:\n got %s\nwant %s", id, got, w)
		}
	}
	ps, err := s.Projects()
	if err != nil || len(ps) != len(want) {
		t.Fatalf("projects %v %d", err, len(ps))
	}
}

// V0.read-shims-migrated: schema 7 writes quiet hours stored as one window as
// a list, drops the View tab's mark from messages and the old decline text
// from results, and leaves everything else as it was.
func TestMigrateReadShims(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fyr.db")
	writeRaw(t, path, map[string][][2]string{
		"projects": {
			{"p_one", `{"id":"p_one","name":"a","quiet":{"from":"17:00","to":"06:00","days":["mon"]},"color":"teal"}`},
			{"p_list", `{"id":"p_list","name":"b","quiet":[{"from":"19:00","to":"08:00"}]}`},
		},
		"project_groups": {{"g_one", `{"id":"g_one","name":"g","quiet":{"from":"00:00","to":"00:00"}}`}},
	}, map[string]string{SchemaKey: "6"})
	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range [][2]string{
		{"user", `{"text":"typed on the view","from":"view-typed"}`},
		{"user", `{"text":"from a thread","from":"t_1"}`},
		{"effect.result", `{"action":"fyr.merge","ok":false,"text":"The user declined it.","declined":true}`},
		{"effect.result", `{"action":"fyr.merge","ok":false,"text":"Not yet.","declined":true}`},
	} {
		if _, err := db.Exec(`INSERT INTO events(at,subject,type,data) VALUES('2026-11-20T00:00:00Z','t_1',?,?)`, ev[0], ev[1]); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, c := range [][3]string{
		{`SELECT data FROM projects WHERE id='p_one'`, "", `{"id":"p_one","name":"a","quiet":[{"from":"17:00","to":"06:00","days":["mon"]}],"color":"teal"}`},
		{`SELECT data FROM projects WHERE id='p_list'`, "", `{"id":"p_list","name":"b","quiet":[{"from":"19:00","to":"08:00"}]}`},
		{`SELECT data FROM project_groups WHERE id='g_one'`, "", `{"id":"g_one","name":"g","quiet":[{"from":"00:00","to":"00:00"}]}`},
		{`SELECT data FROM events WHERE seq=1`, "", `{"text":"typed on the view"}`},
		{`SELECT data FROM events WHERE seq=2`, "", `{"text":"from a thread","from":"t_1"}`},
		{`SELECT data FROM events WHERE seq=3`, "", `{"action":"fyr.merge","ok":false,"declined":true}`},
		{`SELECT data FROM events WHERE seq=4`, "", `{"action":"fyr.merge","ok":false,"text":"Not yet.","declined":true}`},
	} {
		var got string
		if err := s.db.QueryRow(c[0]).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != c[2] {
			t.Errorf("%s:\n got %s\nwant %s", c[0], got, c[2])
		}
	}
	if ps, err := s.Projects(); err != nil || len(ps) != 2 || len(ps[0].Quiet) != 1 || len(ps[1].Quiet) != 1 {
		t.Fatalf("projects %v %+v", err, ps)
	}
}
