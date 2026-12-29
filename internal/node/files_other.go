//go:build !linux

package node

import (
	"context"
	"io"
)

func isFileCapacityError(error) bool { return false }

type unsupportedFileExecutor struct{}

func NewFileExecutor() FileExecutor { return unsupportedFileExecutor{} }
func (unsupportedFileExecutor) Execute(context.Context, FileRequest, string) (FileReply, error) {
	return FileReply{}, ErrUnsupportedOS
}
func RunFileHelper(_ io.Reader, out io.Writer) {
	reply := fileErrorReply(ErrUnsupportedOS)
	_, _ = out.Write(append(append([]byte(`{"status":501,"body":`), reply.Body...), '}'))
}
