package mega

import (
	"crypto/aes"
	"crypto/cipher"
	"encoding/json"
	"errors"
	"strings"
	"sync"
)

var errNoNodeKey = errors.New("mega: no usable key for node")

const unreadableName = "(unreadable)"

type node struct {
	handle string
	parent string
	kind   Kind
	name   string
	size   int64
	ts     int64
	attrs  map[string]any
	key    []byte
	ph     string
}

func (n *node) attrKey() []byte {
	if n.kind == KindFile {
		k, _, _, err := splitFileKey(n.key)
		if err != nil {
			return nil
		}
		return k
	}
	return n.key
}

func (n *node) favorite() bool {
	switch v := n.attrs["fav"].(type) {
	case json.Number:
		return v.String() != "0"
	case int:
		return v != 0
	case float64:
		return v != 0
	case bool:
		return v
	case string:
		return v != "" && v != "0"
	}
	return false
}

func (n *node) clone() node {
	c := *n
	c.attrs = make(map[string]any, len(n.attrs))
	for k, v := range n.attrs {
		c.attrs[k] = v
	}
	c.key = append([]byte(nil), n.key...)
	return c
}

type tree struct {
	mu        sync.RWMutex
	user      string
	master    cipher.Block
	nodes     map[string]*node
	root      string
	inbox     string
	trash     string
	shareKeys map[string][]byte
}

func newTree(user string, master cipher.Block) *tree {
	return &tree{
		user:      user,
		master:    master,
		nodes:     map[string]*node{},
		shareKeys: map[string][]byte{},
	}
}

func truthy(raw json.RawMessage) (string, bool) {
	s := strings.TrimSpace(string(raw))
	switch s {
	case "", "null", "false", "0", `""`:
		return "", false
	case "true":
		return "", true
	}
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		return str, str != ""
	}
	return "", true
}

func (t *tree) pickKey(f fsNode) ([]byte, error) {
	for _, part := range strings.Split(f.Key, "/") {
		uid, enc, ok := strings.Cut(part, ":")
		if !ok || uid != t.user {
			continue
		}
		raw, err := b64dec(enc)
		if err != nil {
			return nil, err
		}
		key, err := ecbDecrypt(t.master, raw)
		if err != nil {
			return nil, err
		}
		want := 16
		if f.T == int(KindFile) {
			want = 32
		}
		if len(key) != want {
			return nil, errNoNodeKey
		}
		return key, nil
	}
	return nil, errNoNodeKey
}

func (t *tree) addLocked(f fsNode) (*node, error) {
	if f.Hash == "" {
		return nil, EBADRESP
	}
	n, exists := t.nodes[f.Hash]
	if !exists {
		n = &node{handle: f.Hash}
	}
	kind := Kind(f.T)
	switch kind {
	case KindFile, KindFolder:
		key, err := t.pickKey(f)
		if err != nil {
			return nil, err
		}
		n.key = key
		n.kind = kind
		n.attrs = map[string]any{}
		n.name = unreadableName
		if ak := n.attrKey(); ak != nil {
			if attrs, err := decryptAttrs(ak, f.Attr); err == nil {
				n.attrs = attrs
				if name, ok := attrs["n"].(string); ok {
					n.name = name
				}
			}
		}
	case KindRoot:
		n.kind = kind
		n.name = "Cloud Drive"
		n.attrs = map[string]any{}
		t.root = f.Hash
	case KindInbox:
		n.kind = kind
		n.name = "Inbox"
		n.attrs = map[string]any{}
		t.inbox = f.Hash
	case KindTrash:
		n.kind = kind
		n.name = "Trash"
		n.attrs = map[string]any{}
		t.trash = f.Hash
	default:
		return nil, EBADRESP
	}
	n.parent = f.Parent
	n.size = f.Sz
	n.ts = f.Ts
	if kind != KindFile {
		n.size = 0
	}
	if s, ok := truthy(f.Ph); ok {
		if s != "" {
			n.ph = s
		} else if n.ph == "" {
			n.ph = "-"
		}
	} else if s, ok := truthy(f.L); ok {
		if s != "" {
			n.ph = s
		} else if n.ph == "" {
			n.ph = "-"
		}
	}
	t.nodes[f.Hash] = n
	return n, nil
}

func (t *tree) loadShareKeys(raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	var list []shareKeyEntry
	if err := json.Unmarshal(raw, &list); err != nil {
		return
	}
	for _, e := range list {
		t.storeShareKey(e.Hash, e.Key)
	}
}

func (t *tree) storeShareKey(handle, enc string) {
	if handle == "" || enc == "" {
		return
	}
	raw, err := b64dec(enc)
	if err != nil {
		return
	}
	key, err := ecbDecrypt(t.master, raw)
	if err != nil || len(key) != aes.BlockSize {
		return
	}
	t.shareKeys[handle] = key
}

func (t *tree) loadPublicHandles(raw json.RawMessage) {
	if len(raw) == 0 {
		return
	}
	var list []phEntry
	if err := json.Unmarshal(raw, &list); err != nil {
		return
	}
	for _, e := range list {
		if n, ok := t.nodes[e.H]; ok && e.Ph != "" && e.D == 0 {
			n.ph = e.Ph
		}
	}
}

func (t *tree) entryLocked(n *node) Entry {
	return Entry{
		Handle:       n.handle,
		ParentHandle: n.parent,
		Name:         n.name,
		Kind:         n.kind,
		Size:         n.size,
		Timestamp:    n.ts,
		Favorite:     n.favorite(),
		Shared:       n.ph != "",
	}
}

func (t *tree) get(handle string) (node, bool) {
	t.mu.RLock()
	defer t.mu.RUnlock()
	n, ok := t.nodes[handle]
	if !ok {
		return node{}, false
	}
	return n.clone(), true
}

func (t *tree) childIndexLocked() map[string][]*node {
	idx := make(map[string][]*node, len(t.nodes))
	for _, n := range t.nodes {
		idx[n.parent] = append(idx[n.parent], n)
	}
	return idx
}

func (t *tree) subtreeLocked(handle string) []*node {
	top, ok := t.nodes[handle]
	if !ok {
		return nil
	}
	idx := t.childIndexLocked()
	out := []*node{top}
	for i := 0; i < len(out); i++ {
		out = append(out, idx[out[i].handle]...)
	}
	return out
}

func (t *tree) isUnderLocked(handle, ancestor string) bool {
	seen := 0
	for cur := handle; cur != "" && seen <= len(t.nodes); seen++ {
		if cur == ancestor {
			return true
		}
		n, ok := t.nodes[cur]
		if !ok {
			return false
		}
		cur = n.parent
	}
	return false
}

func (t *tree) shareChainLocked(handle string) []string {
	var out []string
	seen := 0
	for cur := handle; cur != "" && seen <= len(t.nodes); seen++ {
		if _, ok := t.shareKeys[cur]; ok {
			out = append(out, cur)
		}
		n, ok := t.nodes[cur]
		if !ok {
			break
		}
		cur = n.parent
	}
	return out
}

func (t *tree) removeSubtreeLocked(handle string) {
	for _, n := range t.subtreeLocked(handle) {
		delete(t.nodes, n.handle)
		delete(t.shareKeys, n.handle)
	}
}

func (t *tree) applyEvent(ev scEvent) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch ev.Cmd {
	case "t":
		for _, f := range ev.T.F {
			_, _ = t.addLocked(f)
		}
		return true
	case "u", "a":
		n, ok := t.nodes[ev.N]
		if !ok {
			return true
		}
		if ev.At != "" {
			if ak := n.attrKey(); ak != nil {
				if attrs, err := decryptAttrs(ak, ev.At); err == nil {
					n.attrs = attrs
					if name, ok := attrs["n"].(string); ok {
						n.name = name
					}
				}
			}
		}
		if ev.Ts != 0 {
			n.ts = ev.Ts
		}
		return true
	case "d":
		if ev.Moved != 0 {
			return false
		}
		if _, ok := t.nodes[ev.N]; !ok {
			return false
		}
		t.removeSubtreeLocked(ev.N)
		return true
	case "s2", "s":
		if ev.Ok != "" {
			t.storeShareKey(ev.N, ev.Ok)
		}
		if ev.U == "EXP" {
			if n, ok := t.nodes[ev.N]; ok {
				if r := strings.TrimSpace(string(ev.R)); r != "" && r != "null" && r != `""` {
					if n.ph == "" {
						n.ph = "-"
					}
				} else {
					n.ph = ""
					delete(t.shareKeys, ev.N)
				}
			}
		}
		return true
	case "ph":
		h := ev.H
		if h == "" {
			h = ev.N
		}
		if n, ok := t.nodes[h]; ok {
			if ev.D == 1 {
				n.ph = ""
			} else if ev.Ph != "" {
				n.ph = ev.Ph
			}
		}
		return true
	}
	return false
}
