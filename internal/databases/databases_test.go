package databases

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"metabase-templates/internal/metabase"
)

func TestExportOmitsThePassword(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/database/2":
			w.Write([]byte(`{"id":2,"name":"Warehouse","engine":"postgres","details":{"host":"db.internal","port":5432,"dbname":"warehouse","user":"metabase","password":"super-secret"}}`))
		default:
			w.Write([]byte(`[{"id":2,"name":"Warehouse","engine":"postgres"}]`))
		}
	}))
	defer srv.Close()
	file, err := Export(context.Background(), metabase.New(srv.URL, "k"))
	if err != nil {
		t.Fatal(err)
	}
	path := t.TempDir() + "/databases.yaml"
	if err := Save(path, file); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(text), "super-secret") {
		t.Fatalf("password written: %s", text)
	}
	if file.Databases[0].PasswordEnv != "WAREHOUSE_PASSWORD" {
		t.Fatalf("env = %s", file.Databases[0].PasswordEnv)
	}
}

func TestUpdateOmitsAnEmptyPassword(t *testing.T) {
	var put string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.Method == http.MethodPut:
			put = string(body)
			w.Write([]byte(`{}`))
		case strings.Contains(r.URL.Path, "/database/2"):
			w.Write([]byte(`{"id":2,"name":"Warehouse","engine":"postgres","details":{"host":"old","password":"kept"}}`))
		default:
			w.Write([]byte(`[{"id":2,"name":"Warehouse","engine":"postgres"}]`))
		}
	}))
	defer srv.Close()
	err := Apply(context.Background(), metabase.New(srv.URL, "k"), File{Databases: []Database{{
		Name: "Warehouse", Engine: "postgres", Host: "db.internal", Port: 5432, DBName: "warehouse", User: "metabase", PasswordEnv: "WAREHOUSE_PASSWORD",
	}}}, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(put, "password") || strings.Contains(put, "kept") {
		t.Fatalf("password sent on update: %s", put)
	}
	if !strings.Contains(put, "db.internal") {
		t.Fatalf("host not updated: %s", put)
	}
}
