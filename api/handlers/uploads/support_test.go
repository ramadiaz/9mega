package uploads_test

import (
	"bytes"
	"context"
	"io"
	"sync"
	"sync/atomic"
	"testing"

	"go.laravel.com/laraveltest"

	"app/mega"
	"app/security"
	"app/services"
	"app/tests"
	"app/testsupport"
	"app/transfer"
)

const chunk = 64 << 10

type account struct {
	*testsupport.Client

	gate        chan struct{}
	started     chan struct{}
	opened      atomic.Int32
	closed      atomic.Int32
	uploadCalls atomic.Int32
	failUpload  error
}

func (a *account) Open(ctx context.Context, handle string, offset, length int64) (io.ReadCloser, error) {
	source, err := a.Client.Open(ctx, handle, offset, length)
	if err != nil {
		return nil, err
	}

	a.opened.Add(1)

	return &tracked{ReadCloser: source, owner: a}, nil
}

type tracked struct {
	io.ReadCloser
	owner *account
	once  sync.Once
}

func (t *tracked) Close() error {
	t.once.Do(func() { t.owner.closed.Add(1) })

	return t.ReadCloser.Close()
}

func (a *account) Upload(ctx context.Context, parent, name string, size int64, body io.Reader, progress func(int64)) (mega.Entry, error) {
	a.uploadCalls.Add(1)

	if a.failUpload != nil {
		return mega.Entry{}, a.failUpload
	}

	var data bytes.Buffer

	buffer := make([]byte, chunk)
	first := true

	for {
		if err := ctx.Err(); err != nil {
			return mega.Entry{}, err
		}

		n, err := body.Read(buffer)
		data.Write(buffer[:n])

		if n > 0 && progress != nil {
			progress(int64(data.Len()))
		}

		if first && n > 0 && a.started != nil {
			first = false

			close(a.started)

			if a.gate != nil {
				select {
				case <-a.gate:
				case <-ctx.Done():
					return mega.Entry{}, ctx.Err()
				}
			}
		}

		if err == io.EOF {
			break
		}

		if err != nil {
			return mega.Entry{}, err
		}
	}

	return a.Client.Upload(ctx, parent, name, size, bytes.NewReader(data.Bytes()), nil)
}

type dialer struct {
	mu       sync.Mutex
	accounts map[string]*account
}

func (d *dialer) Login(_ context.Context, email, password, _ string) (mega.Client, mega.Session, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	found, ok := d.accounts[email]
	if !ok || password != "rahasia" {
		return nil, mega.Session{}, mega.ENOENT
	}

	return found, mega.Session{SessionID: "sid-" + email, MasterKey: bytes.Repeat([]byte{7}, 16)}, nil
}

func (d *dialer) Restore(_ context.Context, email string, _ mega.Session) (mega.Client, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	found, ok := d.accounts[email]
	if !ok {
		return nil, mega.ENOENT
	}

	return found, nil
}

type fleet struct {
	client *laraveltest.Client
	dialer *dialer
}

type setupResult struct {
	Secret string `json:"secret"`
}

func newFleet(t *testing.T) *fleet {
	t.Helper()

	d := &dialer{accounts: map[string]*account{}}

	client := tests.New(t, testsupport.WithDialer(d))

	res := client.PostJSON("/api/auth/setup", map[string]string{"password": "kata-sandi-panjang-123"}).AssertOK()

	code, err := security.TOTPAt(res.JSON[setupResult]().Secret, client.Now())
	if err != nil {
		t.Fatal(err)
	}

	client.PostJSON("/api/auth/setup/confirm", map[string]string{"code": code}).AssertOK()

	return &fleet{client: client, dialer: d}
}

func (f *fleet) add(t *testing.T, handle, label string) *account {
	t.Helper()

	email := handle + "@example.com"
	made := &account{Client: testsupport.NewClient(handle, email)}

	f.dialer.mu.Lock()
	f.dialer.accounts[email] = made
	f.dialer.mu.Unlock()

	f.client.PostJSON("/api/accounts", map[string]string{"email": email, "password": "rahasia", "label": label}).AssertOK()

	return made
}

func (f *fleet) jobs(t *testing.T) []transfer.Job {
	t.Helper()

	return services.From(f.client.Context()).Transfers.List()
}
