package mailroute

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"
)

const MaxRequest = 512

func readRequest(reader *bufio.Reader) (string, error) {
	length := 0
	digits := 0
	for {
		c, err := reader.ReadByte()
		if err != nil {
			return "", err
		}
		if c == ':' {
			if digits == 0 {
				return "", errors.New("empty length")
			}
			break
		}
		if c < '0' || c > '9' || digits >= 3 || (digits == 1 && length == 0) {
			return "", errors.New("invalid length")
		}
		length = length*10 + int(c-'0')
		digits++
		if length > MaxRequest {
			return "", errors.New("request too long")
		}
	}
	if length == 0 {
		return "", errors.New("empty request")
	}
	data := make([]byte, length+1)
	if _, err := io.ReadFull(reader, data); err != nil {
		return "", err
	}
	if data[length] != ',' {
		return "", errors.New("missing comma")
	}
	for _, c := range data[:length] {
		if c < 32 || c > 126 {
			return "", errors.New("non-ASCII request")
		}
	}
	return string(data[:length]), nil
}

type Server struct {
	Lookup    LookupFunc
	Authorize func(net.Conn) bool
}

func (s Server) ServeConn(ctx context.Context, c net.Conn) {
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	reader := bufio.NewReaderSize(c, 1024)
	for i := 0; i < 100; i++ {
		if ctx.Err() != nil {
			return
		}
		if c.SetReadDeadline(time.Now().Add(10*time.Second)) != nil {
			return
		}
		request, err := readRequest(reader)
		if err != nil {
			return
		}
		table, key, ok := strings.Cut(request, " ")
		if !ok || table == "" || key == "" {
			return
		}
		query, cancel := context.WithTimeout(ctx, 2*time.Second)
		response := "TEMP 4.3.0 Routing unavailable"
		if s.Lookup != nil {
			response = s.Lookup(query, table, key)
		}
		cancel()
		if len(response) > 512 || strings.ContainsAny(response, "\r\n\x00") {
			response = "TEMP 4.3.0 Invalid routing response"
		}
		if c.SetWriteDeadline(time.Now().Add(5*time.Second)) != nil {
			return
		}
		if _, err = fmt.Fprintf(c, "%s:%s,", strconv.Itoa(len(response)), response); err != nil {
			return
		}
	}
}

func (s Server) Serve(ctx context.Context, listener net.Listener) error {
	return serveAuthorized(ctx, listener, s.Authorize, s.ServeConn)
}

func serveAuthorized(ctx context.Context, listener net.Listener, authorize func(net.Conn) bool, handle func(context.Context, net.Conn)) error {
	var wg sync.WaitGroup
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-ctx.Done():
			listener.Close()
		case <-stop:
		}
	}()
	slots := make(chan struct{}, 32)
	defer wg.Wait()
	for {
		connection, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		if authorize == nil || !authorize(connection) {
			connection.Close()
			continue
		}
		select {
		case slots <- struct{}{}:
		default:
			connection.Close()
			continue
		}
		wg.Go(func() { defer func() { <-slots }(); handle(ctx, connection) })
	}
}
