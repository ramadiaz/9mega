package mega

import (
	"context"
	"crypto/aes"
	"crypto/sha512"
	"errors"
	"fmt"
	"net"
	"net/http"
	"runtime"
	"strings"
	"time"

	"golang.org/x/crypto/pbkdf2"
)

type Options struct {
	BaseURL         string
	HTTPClient      *http.Client
	HTTPS           bool
	Retries         int
	Backoff         time.Duration
	Timeout         time.Duration
	HashcashWorkers int
	Logf            func(format string, args ...any)
}

type dialer struct {
	opts Options
}

func NewDialer(opts Options) Dialer {
	if opts.BaseURL == "" {
		opts.BaseURL = defaultBase
	}
	opts.BaseURL = strings.TrimRight(opts.BaseURL, "/")
	if opts.HTTPClient == nil {
		opts.HTTPClient = newHTTPClient()
	}
	if opts.Retries <= 0 {
		opts.Retries = 5
	}
	if opts.Backoff <= 0 {
		opts.Backoff = 100 * time.Millisecond
	}
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	if opts.HashcashWorkers <= 0 {
		opts.HashcashWorkers = max(1, runtime.NumCPU()/2)
	}
	if opts.Logf == nil {
		opts.Logf = func(string, ...any) {}
	}
	return &dialer{opts: opts}
}

func newHTTPClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			Proxy:               http.ProxyFromEnvironment,
			DialContext:         (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout: 15 * time.Second,
			MaxIdleConnsPerHost: 4,
			IdleConnTimeout:     60 * time.Second,
		},
	}
}

func (d *dialer) newAPI() *apiClient {
	return &apiClient{
		base:    d.opts.BaseURL,
		http:    d.opts.HTTPClient,
		retries: d.opts.Retries,
		backoff: d.opts.Backoff,
		timeout: d.opts.Timeout,
		workers: d.opts.HashcashWorkers,
		https:   d.opts.HTTPS,
		logf:    d.opts.Logf,
	}
}

func (d *dialer) Login(ctx context.Context, email, password, secondFactor string) (Client, Session, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || password == "" {
		return nil, Session{}, EARGS
	}
	api := d.newAPI()
	master, sid, err := d.authenticate(ctx, api, email, password, secondFactor)
	if err != nil {
		return nil, Session{}, err
	}
	api.setSession(sid)
	acc, err := openAccount(ctx, api, email, master)
	if err != nil {
		return nil, Session{}, err
	}
	return acc, Session{SessionID: sid, MasterKey: append([]byte(nil), master...)}, nil
}

func (d *dialer) Restore(ctx context.Context, email string, session Session) (Client, error) {
	if session.SessionID == "" || len(session.MasterKey) != aes.BlockSize {
		return nil, EARGS
	}
	api := d.newAPI()
	api.setSession(session.SessionID)
	return openAccount(ctx, api, strings.ToLower(strings.TrimSpace(email)), append([]byte(nil), session.MasterKey...))
}

func (d *dialer) authenticate(ctx context.Context, api *apiClient, email, password, mfa string) (master []byte, sid string, err error) {
	var pre respPrelogin
	if err := api.call(ctx, cmdPrelogin{Cmd: "us0", User: email}, &pre); err != nil {
		return nil, "", err
	}
	login := cmdLogin{Cmd: "us", User: email, Mfa: mfa}
	var passKey []byte
	switch pre.Version {
	case 1:
		passKey, err = passwordKeyV1(password)
		if err != nil {
			return nil, "", err
		}
		login.Handle, err = stringHashV1(email, passKey)
		if err != nil {
			return nil, "", err
		}
	case 2:
		salt, err := b64dec(pre.Salt)
		if err != nil || len(salt) == 0 {
			return nil, "", errors.New("mega: prelogin returned no salt")
		}
		derived := pbkdf2.Key([]byte(password), salt, 100000, 2*aes.BlockSize, sha512.New)
		passKey = derived[:aes.BlockSize]
		login.Handle = b64enc(derived[aes.BlockSize:])
		sek, err := randomBytes(aes.BlockSize)
		if err != nil {
			return nil, "", err
		}
		login.SessionKey = b64enc(sek)
	default:
		return nil, "", fmt.Errorf("mega: unsupported account version %d", pre.Version)
	}
	var res respLogin
	if err := api.call(ctx, login, &res); err != nil {
		return nil, "", err
	}
	block, err := aes.NewCipher(passKey)
	if err != nil {
		return nil, "", err
	}
	encMaster, err := b64dec(res.Key)
	if err != nil {
		return nil, "", err
	}
	master, err = ecbDecrypt(block, encMaster)
	if err != nil || len(master) != aes.BlockSize {
		return nil, "", EKEY
	}
	if res.Tsid != "" {
		mb, _ := aes.NewCipher(master)
		raw, err := b64dec(res.Tsid)
		if err != nil || len(raw) < 32 {
			return nil, "", EKEY
		}
		check, err := ecbEncrypt(mb, raw[:16])
		if err != nil || string(check) != string(raw[len(raw)-16:]) {
			return nil, "", EKEY
		}
		return master, res.Tsid, nil
	}
	sid, err = decryptSessionID(res.Privk, res.Csid, master)
	if err != nil {
		return nil, "", err
	}
	return master, sid, nil
}

func openAccount(ctx context.Context, api *apiClient, email string, master []byte) (*account, error) {
	block, err := aes.NewCipher(master)
	if err != nil {
		return nil, err
	}
	var user respUser
	if err := api.call(ctx, cmdSimple{Cmd: "ug"}, &user); err != nil {
		return nil, err
	}
	if user.U == "" {
		return nil, EBADRESP
	}
	if email == "" {
		email = strings.ToLower(user.Email)
	}
	acc := newAccount(api, user.U, email, master, block)
	if err := acc.loadTree(ctx); err != nil {
		return nil, err
	}
	acc.startEvents()
	return acc, nil
}

func (a *account) loadTree(ctx context.Context) error {
	var res respFiles
	if err := a.api.call(ctx, cmdFiles{Cmd: "f", C: 1}, &res); err != nil {
		return err
	}
	a.tree.mu.Lock()
	defer a.tree.mu.Unlock()
	a.tree.loadShareKeys(res.Ok)
	for _, f := range res.F {
		if _, err := a.tree.addLocked(f); err != nil {
			a.api.logf("mega: skipping node %s: %v", f.Hash, err)
		}
	}
	a.tree.loadPublicHandles(res.Ph)
	a.sn = res.Sn
	if a.tree.root == "" || a.tree.trash == "" {
		return EBADRESP
	}
	return nil
}
