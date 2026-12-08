package mega

import (
	"bytes"
	"crypto/aes"
	"crypto/sha512"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"golang.org/x/crypto/pbkdf2"
)

type fakeNode struct {
	Handle string
	Parent string
	T      int
	Attr   string
	Key    string
	Size   int64
	Ts     int64
	Ph     string
	Data   []byte
}

type fakeMega struct {
	t            *testing.T
	server       *httptest.Server
	master       []byte
	user         string
	mu           sync.Mutex
	nodes        map[string]*fakeNode
	order        []string
	uploads      map[string]*fakeUpload
	seq          int
	cmds         []map[string]any
	sc           chan string
	hashcashOn   bool
	hashcashSeen string
}

type fakeUpload struct {
	size int64
	data []byte
	got  int64
}

func newFakeMega(t *testing.T) *fakeMega {
	f := &fakeMega{
		t:       t,
		master:  bytes.Repeat([]byte{7}, 16),
		user:    "USERHANDLE1",
		nodes:   map[string]*fakeNode{},
		uploads: map[string]*fakeUpload{},
		sc:      make(chan string, 16),
	}
	f.addNode(&fakeNode{Handle: "ROOT0001", T: 2, Ts: 1})
	f.addNode(&fakeNode{Handle: "INBX0001", T: 3, Ts: 1})
	f.addNode(&fakeNode{Handle: "TRSH0001", T: 4, Ts: 1})
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeMega) addNode(n *fakeNode) {
	f.nodes[n.Handle] = n
	f.order = append(f.order, n.Handle)
}

func (f *fakeMega) newHandle() string {
	f.seq++
	return fmt.Sprintf("N%07d", f.seq)
}

func (f *fakeMega) serve(w http.ResponseWriter, r *http.Request) {
	switch {
	case strings.HasPrefix(r.URL.Path, "/cs"):
		f.serveCS(w, r)
	case strings.HasPrefix(r.URL.Path, "/dl/"):
		f.serveDownload(w, r)
	case strings.HasPrefix(r.URL.Path, "/ul/"):
		f.serveUpload(w, r)
	case strings.HasPrefix(r.URL.Path, "/sc"):
		select {
		case body := <-f.sc:
			io.WriteString(w, body)
		case <-r.Context().Done():
		}
	default:
		http.NotFound(w, r)
	}
}

func (f *fakeMega) serveDownload(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/dl/"), "/")
	f.mu.Lock()
	n := f.nodes[parts[0]]
	f.mu.Unlock()
	if n == nil || len(parts) != 2 {
		http.NotFound(w, r)
		return
	}
	var start, end int64
	fmt.Sscanf(parts[1], "%d-%d", &start, &end)
	if start < 0 || end >= int64(len(n.Data)) || start > end {
		http.Error(w, "range", http.StatusRequestedRangeNotSatisfiable)
		return
	}
	w.Write(n.Data[start : end+1])
}

func (f *fakeMega) serveUpload(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/ul/"), "/")
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	up := f.uploads[parts[0]]
	if up == nil {
		http.NotFound(w, r)
		return
	}
	pos, _ := strconv.ParseInt(parts[1], 10, 64)
	if pos != up.got {
		http.Error(w, "out of order", http.StatusBadRequest)
		return
	}
	up.data = append(up.data, body...)
	up.got += int64(len(body))
	if up.got == up.size {
		io.WriteString(w, "UP"+parts[0])
	}
}

func (f *fakeMega) serveCS(w http.ResponseWriter, r *http.Request) {
	if f.hashcashOn && r.Header.Get("X-Hashcash") == "" {
		w.Header().Set("X-Hashcash", "1:255:1700000000:"+b64enc(bytes.Repeat([]byte{9}, 48)))
		w.WriteHeader(http.StatusPaymentRequired)
		return
	}
	if f.hashcashOn {
		f.mu.Lock()
		f.hashcashSeen = r.Header.Get("X-Hashcash")
		f.mu.Unlock()
	}
	var cmds []map[string]any
	if err := json.NewDecoder(r.Body).Decode(&cmds); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]any, 0, len(cmds))
	for _, c := range cmds {
		f.cmds = append(f.cmds, c)
		out = append(out, f.handle(c))
	}
	json.NewEncoder(w).Encode(out)
}

func (f *fakeMega) nodeJSON(n *fakeNode) map[string]any {
	m := map[string]any{"h": n.Handle, "p": n.Parent, "u": f.user, "t": n.T, "ts": n.Ts}
	if n.T < 2 {
		m["a"] = n.Attr
		m["k"] = f.user + ":" + n.Key
	}
	if n.T == 0 {
		m["s"] = n.Size
	}
	if n.Ph != "" {
		m["ph"] = n.Ph
	}
	return m
}

func (f *fakeMega) handle(c map[string]any) any {
	switch c["a"] {
	case "us0":
		return map[string]any{"v": 2, "s": b64enc([]byte("saltsaltsaltsalt"))}
	case "us":
		derived := pbkdf2.Key([]byte("secret"), []byte("saltsaltsaltsalt"), 100000, 32, sha512.New)
		if c["uh"] != b64enc(derived[16:]) {
			return -9
		}
		block, _ := aes.NewCipher(derived[:16])
		encMaster, _ := ecbEncrypt(block, f.master)
		mb, _ := aes.NewCipher(f.master)
		sidBase := bytes.Repeat([]byte{3}, 16)
		tail, _ := ecbEncrypt(mb, sidBase)
		tsid := append(append([]byte{}, sidBase...), tail...)
		return map[string]any{"k": b64enc(encMaster), "tsid": b64enc(tsid), "u": f.user}
	case "ug":
		return map[string]any{"u": f.user, "email": "user@example.test"}
	case "uq":
		return map[string]any{"mstrg": 1000, "cstrg": 10, "mxfer": 500, "caxfer": 5, "csxfer": 7, "utype": 0}
	case "f":
		list := make([]any, 0, len(f.order))
		for _, h := range f.order {
			list = append(list, f.nodeJSON(f.nodes[h]))
		}
		return map[string]any{"f": list, "sn": "SN1"}
	case "u":
		f.seq++
		id := fmt.Sprintf("U%d", f.seq)
		f.uploads[id] = &fakeUpload{size: int64(c["s"].(float64))}
		return map[string]any{"p": f.server.URL + "/ul/" + id}
	case "g":
		n := f.nodes[c["n"].(string)]
		if n == nil {
			return map[string]any{"e": -9}
		}
		return map[string]any{"g": f.server.URL + "/dl/" + n.Handle, "s": n.Size, "at": n.Attr}
	case "p":
		return f.handlePut(c)
	case "m":
		n := f.nodes[c["n"].(string)]
		if n == nil {
			return -9
		}
		n.Parent = c["t"].(string)
		return 0
	case "a":
		n := f.nodes[c["n"].(string)]
		if n == nil {
			return -9
		}
		n.Attr = c["at"].(string)
		return 0
	case "d":
		delete(f.nodes, c["n"].(string))
		return 0
	case "l":
		n := f.nodes[c["n"].(string)]
		if n == nil {
			return -9
		}
		if c["d"] != nil {
			n.Ph = ""
			return 0
		}
		n.Ph = "PUB" + n.Handle
		return n.Ph
	case "s2":
		return map[string]any{"r": []int{0}}
	}
	return -2
}

func (f *fakeMega) handlePut(c map[string]any) any {
	target := c["t"].(string)
	items := c["n"].([]any)
	mapping := map[string]string{}
	var created []any
	for _, it := range items {
		m := it.(map[string]any)
		h, _ := m["h"].(string)
		nh := f.newHandle()
		mapping[h] = nh
		n := &fakeNode{Handle: nh, T: int(m["t"].(float64)), Attr: m["a"].(string), Key: m["k"].(string), Ts: 100}
		if p, ok := m["p"].(string); ok && p != "" {
			n.Parent = mapping[p]
		} else {
			n.Parent = target
		}
		if strings.HasPrefix(h, "UP") {
			up := f.uploads[strings.TrimPrefix(h, "UP")]
			n.Data = up.data
			n.Size = int64(len(up.data))
		} else if n.T == 0 {
			var src *fakeNode
			ph, _ := m["ph"].(string)
			for _, s := range f.nodes {
				if s.T == 0 && ((ph != "" && s.Ph == ph) || (ph == "" && s.Handle == h)) {
					src = s
				}
			}
			if ph != "" && src == nil {
				return -9
			}
			if src != nil {
				n.Data = src.Data
				n.Size = src.Size
			}
		}
		f.addNode(n)
		created = append(created, f.nodeJSON(n))
	}
	return map[string]any{"f": created}
}

func (f *fakeMega) dialer() Dialer {
	return NewDialer(Options{BaseURL: f.server.URL, Retries: 1, Backoff: 1, HashcashWorkers: 2})
}

func (f *fakeMega) login(t *testing.T) (Client, Session) {
	c, s, err := f.dialer().Login(t.Context(), "User@Example.test", "secret", "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c, s
}

func (f *fakeMega) nodeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.nodes)
}

func (f *fakeMega) lastCmd(name string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.cmds) - 1; i >= 0; i-- {
		if f.cmds[i]["a"] == name {
			return f.cmds[i]
		}
	}
	return nil
}
