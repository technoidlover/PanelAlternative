package mailroute

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestBoundedNetstrings(t *testing.T) {
	for _, raw := range []string{"", ":a,", "0:,", "01:x,", "513:" + strings.Repeat("a", 513) + ",", "4:abc,", "3:abc.", "2:a\n,"} {
		if _, err := readRequest(bufio.NewReader(strings.NewReader(raw))); err == nil {
			t.Errorf("accepted malformed frame %q", raw[:min(len(raw), 16)])
		}
	}
	reader := bufio.NewReader(strings.NewReader("3:abc,3:def,"))
	for _, want := range []string{"abc", "def"} {
		got, err := readRequest(reader)
		if err != nil || got != want {
			t.Fatal(got, err)
		}
	}
}
func TestSocketmapMultipleQueriesAndOpaqueErrors(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	b.SetDeadline(time.Now().Add(time.Second))
	s := Server{Lookup: func(_ context.Context, table, key string) string {
		if table == "recipients" && key == "info@example.test" {
			return "OK 1"
		}
		return "NOTFOUND "
	}}
	go s.ServeConn(context.Background(), a)
	for _, request := range []string{"recipients info@example.test", "transport missing@example.test"} {
		fmt.Fprintf(b, "%d:%s,", len(request), request)
		reader := bufio.NewReader(b)
		response, err := readRequest(reader)
		want := "NOTFOUND "
		if strings.HasPrefix(request, "recipients") {
			want = "OK 1"
		}
		if err != nil || response != want {
			t.Fatal(response, err)
		}
	}
}
func TestSocketmapResponseCannotInjectFrames(t *testing.T) {
	a, b := net.Pipe()
	defer b.Close()
	b.SetDeadline(time.Now().Add(time.Second))
	s := Server{Lookup: func(context.Context, string, string) string { return "OK 1\nOK injected" }}
	go s.ServeConn(context.Background(), a)
	fmt.Fprint(b, "13:domains a.com,")
	got, err := readRequest(bufio.NewReader(b))
	if err != nil || !strings.HasPrefix(got, "TEMP ") {
		t.Fatal(got, err)
	}
}
func TestRoutingKeysCannotBecomePathsOrWildcards(t *testing.T) {
	for _, key := range []string{"user+tag@example.test", "a..b@example.test", "a.@example.test", "../etc@x.test", "A@example.test", "a@EXAMPLE.test", "a@x.test\n", "@x.test", "a@.test", "a@x.test:25"} {
		if validAddress(key) {
			t.Fatalf("unsafe address %q", key)
		}
	}
	for _, key := range []string{"*.example.test", ".example.test", "example.test.", "../etc", "localhost", "EXAMPLE.test"} {
		if validDomain(key) {
			t.Fatal(key)
		}
	}
	if !validAddress("info@example.test") {
		t.Fatal("valid address rejected")
	}
}

func FuzzNetstringParser(f *testing.F) {
	for _, input := range []string{"3:abc,", "0:,", "512:", "01:a,"} {
		f.Add(input)
	}
	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 2048 {
			return
		}
		_, _ = readRequest(bufio.NewReader(io.LimitReader(bytes.NewBufferString(input), 2048)))
	})
}
