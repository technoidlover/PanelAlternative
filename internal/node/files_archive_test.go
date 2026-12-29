package node

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestArchiveRequestContract(t *testing.T) {
	for _, op := range []string{"compress", "extract", "archive_list"} {
		req := FileRequest{Username: "alpha", Operation: op, Area: "public_html", Path: "source", ExpectedVersion: strings.Repeat("a", 64)}
		if op == "compress" {
			req.Destination = "new.ZIP"
		}
		if op == "extract" {
			req.Destination = "new"
		}
		if err := validateFileRequest(req); err != nil {
			t.Fatal(op, err)
		}
		for _, field := range []string{"version", "hash", "content", "mode", "destination"} {
			t.Run(op+"/"+field, func(t *testing.T) {
				bad := req
				switch field {
				case "version":
					bad.ExpectedVersion = ""
				case "hash":
					bad.ExpectedSHA256 = strings.Repeat("b", 64)
				case "content":
					bad.ContentBase64 = "YQ=="
				case "mode":
					bad.Mode = "0755"
				case "destination":
					if op == "archive_list" {
						bad.Destination = "new"
					} else {
						bad.Destination = ""
					}
				}
				if validateFileRequest(bad) == nil {
					t.Fatal("accepted invalid request")
				}
			})
		}
		if op == "archive_list" {
			continue
		}
		for _, dest := range []string{"source", "source/new.zip", "../new.zip", "/new.zip", "a//new.zip"} {
			req.Destination = dest
			if validateFileRequest(req) == nil {
				t.Fatal(op, dest)
			}
		}
	}
	req := FileRequest{Username: "alpha", Operation: "compress", Area: "app", Path: "a", Destination: "b.tar", ExpectedVersion: strings.Repeat("a", 64)}
	if validateFileRequest(req) == nil {
		t.Fatal("compress accepted non-ZIP destination")
	}
}

func compressManyTestRequest() FileRequest {
	return FileRequest{Username: "alpha", Operation: "compress_many", Area: "public_html", Destination: "out.ZIP", Sources: []ArchiveSource{{Path: "folder/b", ExpectedVersion: strings.Repeat("b", 64)}, {Path: "folder/a", ExpectedVersion: strings.Repeat("a", 64)}}}
}

func TestCompressManyRequestContract(t *testing.T) {
	req := compressManyTestRequest()
	data, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeFileRequest(strings.NewReader(string(data)))
	if err != nil || !reflect.DeepEqual(decoded, req) {
		t.Fatal(decoded, err)
	}
	for name, mutate := range map[string]func(*FileRequest){
		"path":               func(r *FileRequest) { r.Path = "folder/a" },
		"version":            func(r *FileRequest) { r.ExpectedVersion = strings.Repeat("a", 64) },
		"hash":               func(r *FileRequest) { r.ExpectedSHA256 = strings.Repeat("a", 64) },
		"content":            func(r *FileRequest) { r.ContentBase64 = "YQ==" },
		"mode":               func(r *FileRequest) { r.Mode = "0644" },
		"nil sources":        func(r *FileRequest) { r.Sources = nil },
		"empty sources":      func(r *FileRequest) { r.Sources = []ArchiveSource{} },
		"missing version":    func(r *FileRequest) { r.Sources[1].ExpectedVersion = "" },
		"short version":      func(r *FileRequest) { r.Sources[1].ExpectedVersion = "abc" },
		"uppercase version":  func(r *FileRequest) { r.Sources[1].ExpectedVersion = strings.Repeat("A", 64) },
		"duplicate":          func(r *FileRequest) { r.Sources[1] = r.Sources[0] },
		"mixed parents":      func(r *FileRequest) { r.Sources[1].Path = "other/a" },
		"ancestor":           func(r *FileRequest) { r.Sources[1].Path = "folder/b/child" },
		"empty path":         func(r *FileRequest) { r.Sources[1].Path = "" },
		"traversal":          func(r *FileRequest) { r.Sources[1].Path = "folder/../a" },
		"absolute":           func(r *FileRequest) { r.Sources[1].Path = "/folder/a" },
		"backslash":          func(r *FileRequest) { r.Sources[1].Path = "folder\\a" },
		"non zip":            func(r *FileRequest) { r.Destination = "out.tar" },
		"empty destination":  func(r *FileRequest) { r.Destination = "" },
		"unsafe destination": func(r *FileRequest) { r.Destination = "../out.zip" },
		"inside first":       func(r *FileRequest) { r.Destination = "folder/b/out.zip" },
		"inside later":       func(r *FileRequest) { r.Destination = "folder/a/out.zip" },
		"same destination":   func(r *FileRequest) { r.Sources[1].Path = "folder/out.zip"; r.Destination = "folder/out.zip" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := compressManyTestRequest()
			mutate(&bad)
			if validateFileRequest(bad) == nil {
				t.Fatal("accepted invalid batch", bad)
			}
		})
	}
	req.Sources = nil
	for i := 0; i < 1000; i++ {
		req.Sources = append(req.Sources, ArchiveSource{Path: fmt.Sprintf("file-%d", i), ExpectedVersion: strings.Repeat("a", 64)})
	}
	if err := validateFileRequest(req); err != nil {
		t.Fatal("rejected source limit", err)
	}
	req.Sources = append(req.Sources, ArchiveSource{Path: "extra", ExpectedVersion: strings.Repeat("a", 64)})
	requireFileError(t, validateFileRequest(req), 400, "invalid_request")
	// Unknown fields inside a source must also fail strict decoding.
	body := `{"username":"alpha","operation":"compress_many","area":"app","destination":"out.zip","sources":[{"path":"a","expected_version":"` + strings.Repeat("a", 64) + `","area":"tmp"}]}`
	_, err = decodeFileRequest(strings.NewReader(body))
	requireFileError(t, err, 400, "invalid_request")
}

func TestOtherFileOperationsRejectSources(t *testing.T) {
	for _, op := range []string{"list", "read", "write", "mkdir", "delete", "rename", "move", "copy", "chmod", "compress", "archive_list", "extract"} {
		req := FileRequest{Username: "alpha", Operation: op, Area: "app", Path: "source"}
		if op == "chmod" {
			req.Mode = "0644"
		}
		switch op {
		case "rename", "move", "copy", "compress", "extract":
			req.Destination = "other.zip"
		}
		switch op {
		case "rename", "move", "copy", "chmod", "compress", "archive_list", "extract":
			req.ExpectedVersion = strings.Repeat("a", 64)
		}
		if err := validateFileRequest(req); err != nil {
			t.Fatal("bad control", op, err)
		}
		for _, value := range []string{"null", "[]"} {
			body, err := json.Marshal(req)
			if err != nil {
				t.Fatal(err)
			}
			body = append(body[:len(body)-1], []byte(`,"sources":`+value+`}`)...)
			_, err = decodeFileRequest(strings.NewReader(string(body)))
			requireFileError(t, err, 400, "invalid_request")
		}
		for _, sources := range [][]ArchiveSource{{}, {{Path: "a", ExpectedVersion: strings.Repeat("a", 64)}}} {
			req.Sources = sources
			requireFileError(t, validateFileRequest(req), 400, "invalid_request")
		}
	}
}
