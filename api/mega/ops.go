package mega

import (
	"context"
	"crypto/aes"
	"crypto/rand"
	"fmt"
	"strings"
)

const placeholderHandle = "xxxxxxxx"

func (a *account) encryptNodeKey(key []byte) (string, error) {
	enc, err := ecbEncrypt(a.block, key)
	if err != nil {
		return "", err
	}
	return b64enc(enc), nil
}

func (a *account) crFor(parent string, keys [][]byte) ([]any, error) {
	a.tree.mu.RLock()
	chain := a.tree.shareChainLocked(parent)
	shareKeys := make([][]byte, len(chain))
	for i, h := range chain {
		shareKeys[i] = a.tree.shareKeys[h]
	}
	a.tree.mu.RUnlock()
	if len(chain) == 0 {
		return nil, nil
	}
	var triples []any
	for i, sk := range shareKeys {
		block, err := aes.NewCipher(sk)
		if err != nil {
			return nil, err
		}
		for j, k := range keys {
			enc, err := ecbEncrypt(block, k)
			if err != nil {
				return nil, err
			}
			triples = append(triples, i, j, b64enc(enc))
		}
	}
	shares := make([]any, len(chain))
	for i, h := range chain {
		shares[i] = h
	}
	return []any{shares, []any{}, triples}, nil
}

func (a *account) lookup(handle string) (node, error) {
	n, ok := a.tree.get(handle)
	if !ok {
		return node{}, ENOENT
	}
	return n, nil
}

func (a *account) lookupFolder(handle string) (node, error) {
	n, err := a.lookup(handle)
	if err != nil {
		return node{}, err
	}
	if n.kind == KindFile {
		return node{}, EARGS
	}
	return n, nil
}

func (a *account) lookupMovable(handle string) (node, error) {
	n, err := a.lookup(handle)
	if err != nil {
		return node{}, err
	}
	if n.kind != KindFile && n.kind != KindFolder {
		return node{}, EARGS
	}
	return n, nil
}

func (a *account) inTrash(handle string) bool {
	a.tree.mu.RLock()
	defer a.tree.mu.RUnlock()
	return a.tree.trash != "" && a.tree.isUnderLocked(handle, a.tree.trash)
}

func (a *account) writeAttrs(ctx context.Context, n node, mutate func(map[string]any)) error {
	key := n.attrKey()
	if key == nil {
		return EKEY
	}
	attrs := make(map[string]any, len(n.attrs)+1)
	for k, v := range n.attrs {
		attrs[k] = v
	}
	mutate(attrs)
	enc, err := encryptAttrs(key, attrs)
	if err != nil {
		return err
	}
	if err := a.api.call(ctx, cmdSetAttr{Cmd: "a", N: n.handle, Attr: enc}, nil); err != nil {
		return err
	}
	a.tree.mu.Lock()
	if cur, ok := a.tree.nodes[n.handle]; ok {
		cur.attrs = attrs
		if name, ok := attrs["n"].(string); ok {
			cur.name = name
		}
	}
	a.tree.mu.Unlock()
	return nil
}

func (a *account) entryOrErr(handle string) (Entry, error) {
	e, ok := a.Entry(handle)
	if !ok {
		return Entry{}, ENOENT
	}
	return e, nil
}

func (a *account) CreateFolder(ctx context.Context, parent, name string) (Entry, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Entry{}, EARGS
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	if _, err := a.lookupFolder(parent); err != nil {
		return Entry{}, err
	}
	key, err := randomBytes(aes.BlockSize)
	if err != nil {
		return Entry{}, err
	}
	attr, err := encryptAttrs(key, map[string]any{"n": name})
	if err != nil {
		return Entry{}, err
	}
	encKey, err := a.encryptNodeKey(key)
	if err != nil {
		return Entry{}, err
	}
	cr, err := a.crFor(parent, [][]byte{key})
	if err != nil {
		return Entry{}, err
	}
	cmd := cmdPut{Cmd: "p", T: parent, N: []putNode{{H: placeholderHandle, T: int(KindFolder), A: attr, K: encKey}}, Cr: cr}
	var res respPut
	if err := a.api.call(ctx, cmd, &res); err != nil {
		return Entry{}, err
	}
	created, err := a.absorb(res.F, parent)
	if err != nil {
		return Entry{}, err
	}
	return created, nil
}

func (a *account) absorb(nodes []fsNode, parent string) (Entry, error) {
	a.tree.mu.Lock()
	defer a.tree.mu.Unlock()
	var top Entry
	found := false
	for _, f := range nodes {
		n, err := a.tree.addLocked(f)
		if err != nil {
			return Entry{}, err
		}
		if !found && f.Parent == parent {
			top = a.tree.entryLocked(n)
			found = true
		}
	}
	if !found {
		return Entry{}, EBADRESP
	}
	return top, nil
}

func (a *account) Rename(ctx context.Context, handle, name string) (Entry, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Entry{}, EARGS
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	n, err := a.lookupMovable(handle)
	if err != nil {
		return Entry{}, err
	}
	if err := a.writeAttrs(ctx, n, func(m map[string]any) { m["n"] = name }); err != nil {
		return Entry{}, err
	}
	return a.entryOrErr(handle)
}

func (a *account) SetFavorite(ctx context.Context, handle string, favorite bool) (Entry, error) {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	n, err := a.lookupMovable(handle)
	if err != nil {
		return Entry{}, err
	}
	if n.favorite() != favorite {
		err = a.writeAttrs(ctx, n, func(m map[string]any) {
			if favorite {
				m["fav"] = 1
			} else {
				delete(m, "fav")
			}
		})
		if err != nil {
			return Entry{}, err
		}
	}
	return a.entryOrErr(handle)
}

func (a *account) Move(ctx context.Context, handle, parent string) error {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	if parent == a.TrashHandle() {
		return a.trash(ctx, handle)
	}
	return a.move(ctx, handle, parent)
}

func (a *account) move(ctx context.Context, handle, parent string) error {
	n, err := a.lookupMovable(handle)
	if err != nil {
		return err
	}
	if _, err := a.lookupFolder(parent); err != nil {
		return err
	}
	a.tree.mu.RLock()
	circular := a.tree.isUnderLocked(parent, handle)
	a.tree.mu.RUnlock()
	if circular {
		return ECIRCULAR
	}
	if n.parent == parent {
		return nil
	}
	if err := a.api.call(ctx, cmdMove{Cmd: "m", N: handle, T: parent}, nil); err != nil {
		return err
	}
	a.tree.mu.Lock()
	if cur, ok := a.tree.nodes[handle]; ok {
		cur.parent = parent
	}
	a.tree.mu.Unlock()
	if _, has := n.attrs["rr"]; has {
		fresh, err := a.lookup(handle)
		if err == nil {
			if err := a.writeAttrs(ctx, fresh, func(m map[string]any) { delete(m, "rr") }); err != nil {
				a.api.logf("mega: clearing restore attribute on %s: %v", handle, err)
			}
		}
	}
	return nil
}

func (a *account) Trash(ctx context.Context, handle string) error {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	return a.trash(ctx, handle)
}

func (a *account) trash(ctx context.Context, handle string) error {
	n, err := a.lookupMovable(handle)
	if err != nil {
		return err
	}
	if a.inTrash(handle) {
		return nil
	}
	trash := a.TrashHandle()
	origin := n.parent
	if err := a.writeAttrs(ctx, n, func(m map[string]any) { m["rr"] = origin }); err != nil {
		return err
	}
	if err := a.api.call(ctx, cmdMove{Cmd: "m", N: handle, T: trash}, nil); err != nil {
		return err
	}
	a.tree.mu.Lock()
	if cur, ok := a.tree.nodes[handle]; ok {
		cur.parent = trash
	}
	a.tree.mu.Unlock()
	return nil
}

func (a *account) Restore(ctx context.Context, handle string) error {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	n, err := a.lookupMovable(handle)
	if err != nil {
		return err
	}
	if !a.inTrash(handle) {
		return EARGS
	}
	target := a.RootHandle()
	if rr, ok := n.attrs["rr"].(string); ok && rr != "" {
		if dest, ok := a.tree.get(rr); ok && dest.kind != KindFile && !a.inTrash(rr) {
			target = rr
		}
	}
	return a.move(ctx, handle, target)
}

func (a *account) Destroy(ctx context.Context, handle string) error {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	if _, err := a.lookupMovable(handle); err != nil {
		return err
	}
	if err := a.api.call(ctx, cmdDelete{Cmd: "d", N: handle}, nil); err != nil {
		return err
	}
	a.tree.mu.Lock()
	a.tree.removeSubtreeLocked(handle)
	a.tree.mu.Unlock()
	return nil
}

func (a *account) CopyWithin(ctx context.Context, handle, parent string) (Entry, error) {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	src, err := a.lookupMovable(handle)
	if err != nil {
		return Entry{}, err
	}
	if _, err := a.lookupFolder(parent); err != nil {
		return Entry{}, err
	}
	a.tree.mu.RLock()
	circular := a.tree.isUnderLocked(parent, handle)
	var subtree []node
	for _, n := range a.tree.subtreeLocked(handle) {
		subtree = append(subtree, n.clone())
	}
	a.tree.mu.RUnlock()
	if circular {
		return Entry{}, ECIRCULAR
	}
	nodes := make([]putNode, 0, len(subtree))
	keys := make([][]byte, 0, len(subtree))
	for _, n := range subtree {
		ak := n.attrKey()
		if ak == nil {
			return Entry{}, EKEY
		}
		attrs := make(map[string]any, len(n.attrs))
		for k, v := range n.attrs {
			attrs[k] = v
		}
		for _, k := range []string{"rr", "fav", "lbl", "sen"} {
			delete(attrs, k)
		}
		nodeKey := n.key
		if n.kind == KindFolder {
			nodeKey, err = randomBytes(aes.BlockSize)
			if err != nil {
				return Entry{}, err
			}
			ak = nodeKey
		}
		enc, err := encryptAttrs(ak, attrs)
		if err != nil {
			return Entry{}, err
		}
		encKey, err := a.encryptNodeKey(nodeKey)
		if err != nil {
			return Entry{}, err
		}
		pn := putNode{H: n.handle, T: int(n.kind), A: enc, K: encKey}
		if n.handle != src.handle {
			pn.P = n.parent
		}
		nodes = append(nodes, pn)
		keys = append(keys, nodeKey)
	}
	cr, err := a.crFor(parent, keys)
	if err != nil {
		return Entry{}, err
	}
	cmd := cmdPut{Cmd: "p", T: parent, N: nodes, Cr: cr}
	var res respPut
	if err := a.api.call(ctx, cmd, &res); err != nil {
		return Entry{}, err
	}
	return a.absorb(res.F, parent)
}

func (a *account) Share(ctx context.Context, handle string) (string, error) {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	n, err := a.lookupMovable(handle)
	if err != nil {
		return "", err
	}
	var shareKey []byte
	if n.kind == KindFolder {
		shareKey, err = a.ensureFolderShare(ctx, n)
		if err != nil {
			return "", err
		}
	}
	var ph string
	if err := a.api.call(ctx, cmdLink{Cmd: "l", N: handle}, &ph); err != nil {
		return "", err
	}
	if ph == "" {
		return "", EBADRESP
	}
	a.tree.mu.Lock()
	if cur, ok := a.tree.nodes[handle]; ok {
		cur.ph = ph
	}
	a.tree.mu.Unlock()
	if n.kind == KindFolder {
		return fmt.Sprintf("https://mega.nz/folder/%s#%s", ph, b64enc(shareKey)), nil
	}
	return fmt.Sprintf("https://mega.nz/file/%s#%s", ph, b64enc(n.key)), nil
}

func (a *account) ensureFolderShare(ctx context.Context, n node) ([]byte, error) {
	a.tree.mu.RLock()
	key, have := a.tree.shareKeys[n.handle]
	a.tree.mu.RUnlock()
	if have {
		return key, nil
	}
	if n.ph != "" {
		return nil, EKEY
	}
	key = make([]byte, aes.BlockSize)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	okEnc, err := a.encryptNodeKey(key)
	if err != nil {
		return nil, err
	}
	if len(n.handle) != 8 {
		return nil, EARGS
	}
	ha, err := a.encryptNodeKey([]byte(n.handle + n.handle))
	if err != nil {
		return nil, err
	}
	shareBlock, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	a.tree.mu.RLock()
	subtree := a.tree.subtreeLocked(n.handle)
	handles := make([]any, 0, len(subtree))
	var triples []any
	for j, s := range subtree {
		handles = append(handles, s.handle)
		enc, err := ecbEncrypt(shareBlock, s.key)
		if err != nil {
			a.tree.mu.RUnlock()
			return nil, err
		}
		triples = append(triples, 0, j, b64enc(enc))
	}
	a.tree.mu.RUnlock()
	cmd := cmdShare{
		Cmd: "s2",
		N:   n.handle,
		S:   []shareTarget{{U: "EXP", R: 0}},
		Ok:  okEnc,
		Ha:  ha,
		Cr:  []any{[]any{n.handle}, handles, triples},
	}
	var res respShare
	if err := a.api.call(ctx, cmd, &res); err != nil {
		return nil, err
	}
	if len(res.R) > 0 && res.R[0] < 0 {
		return nil, parseError(ErrorCode(res.R[0]))
	}
	a.tree.mu.Lock()
	a.tree.shareKeys[n.handle] = key
	a.tree.mu.Unlock()
	return key, nil
}

func (a *account) Unshare(ctx context.Context, handle string) error {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	n, err := a.lookupMovable(handle)
	if err != nil {
		return err
	}
	if n.kind == KindFolder {
		cmd := cmdShare{Cmd: "s2", N: handle, S: []shareTarget{{U: "EXP", R: ""}}, Ha: ""}
		var res respShare
		if err := a.api.call(ctx, cmd, &res); err != nil {
			return err
		}
		if len(res.R) > 0 && res.R[0] < 0 {
			return parseError(ErrorCode(res.R[0]))
		}
	} else if err := a.api.call(ctx, cmdLink{Cmd: "l", N: handle, D: 1}, nil); err != nil {
		return err
	}
	a.tree.mu.Lock()
	if cur, ok := a.tree.nodes[handle]; ok {
		cur.ph = ""
	}
	a.tree.mu.Unlock()
	return nil
}
