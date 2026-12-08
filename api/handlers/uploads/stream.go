package uploads

import (
	"context"
	"io"
	"sync"

	"app/mega"
)

const copyBuffer = 256 << 10

type guarded struct {
	io.ReadCloser
	once sync.Once
	stop func() bool
}

func (g *guarded) Close() error {
	var err error

	g.once.Do(func() {
		g.stop()
		err = g.ReadCloser.Close()
	})

	return err
}

func openGuarded(ctx context.Context, client mega.Client, handle string, offset, length int64) (io.ReadCloser, error) {
	source, err := client.Open(ctx, handle, offset, length)
	if err != nil {
		return nil, err
	}

	guard := &guarded{ReadCloser: source}
	guard.stop = context.AfterFunc(ctx, func() {
		guard.once.Do(func() {
			_ = source.Close()
		})
	})

	return guard, nil
}

func pump(w io.Writer, source io.Reader, want int64) error {
	buffer := make([]byte, copyBuffer)

	written, err := io.CopyBuffer(struct{ io.Writer }{w}, io.LimitReader(source, want), buffer)
	if err != nil {
		return err
	}

	if written != want {
		return io.ErrUnexpectedEOF
	}

	return nil
}
