package mega

import (
	"context"
	"crypto/aes"
	"strings"
)

func (a *account) Export(ctx context.Context, handle string) (FileLink, error) {
	a.opMu.Lock()
	defer a.opMu.Unlock()
	n, err := a.lookup(handle)
	if err != nil {
		return FileLink{}, err
	}
	if n.kind != KindFile {
		return FileLink{}, EARGS
	}
	if len(n.key) != 32 {
		return FileLink{}, EKEY
	}
	ph := n.ph
	created := ph == ""
	if ph == "" || ph == "-" {
		ph = ""
		if err := a.api.call(ctx, cmdLink{Cmd: "l", N: handle}, &ph); err != nil {
			return FileLink{}, err
		}
		if ph == "" {
			return FileLink{}, EBADRESP
		}
		a.tree.mu.Lock()
		if cur, ok := a.tree.nodes[handle]; ok {
			cur.ph = ph
		}
		a.tree.mu.Unlock()
	}
	return FileLink{
		PublicHandle: ph,
		Key:          append([]byte(nil), n.key...),
		Name:         n.name,
		Size:         n.size,
		Created:      created,
	}, nil
}

func (a *account) Import(ctx context.Context, parent string, links []FileLink) ([]Entry, error) {
	if len(links) == 0 {
		return nil, nil
	}
	a.opMu.Lock()
	defer a.opMu.Unlock()
	if _, err := a.lookupFolder(parent); err != nil {
		return nil, err
	}
	nodes := make([]putNode, 0, len(links))
	keys := make([][]byte, 0, len(links))
	for _, l := range links {
		name := strings.TrimSpace(l.Name)
		if l.PublicHandle == "" || name == "" {
			return nil, EARGS
		}
		fileKey, _, _, err := splitFileKey(l.Key)
		if err != nil {
			return nil, err
		}
		attr, err := encryptAttrs(fileKey, map[string]any{"n": name})
		if err != nil {
			return nil, err
		}
		encKey, err := a.encryptNodeKey(l.Key)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, putNode{T: int(KindFile), Ph: l.PublicHandle, A: attr, K: encKey})
		keys = append(keys, l.Key)
	}
	cr, err := a.crFor(parent, keys)
	if err != nil {
		return nil, err
	}
	var res respPut
	if err := a.api.call(ctx, cmdPut{Cmd: "p", T: parent, N: nodes, Cr: cr}, &res); err != nil {
		return nil, err
	}
	return a.absorbAll(res.F, parent)
}

func (a *account) absorbAll(nodes []fsNode, parent string) ([]Entry, error) {
	a.tree.mu.Lock()
	defer a.tree.mu.Unlock()
	var out []Entry
	for _, f := range nodes {
		n, err := a.tree.addLocked(f)
		if err != nil {
			return nil, err
		}
		n.ph = ""
		if f.Parent == parent {
			out = append(out, a.tree.entryLocked(n))
		}
	}
	if len(out) == 0 {
		return nil, EBADRESP
	}
	return out, nil
}

func (a *account) PrepareUpload(ctx context.Context, size int64) (UploadTicket, error) {
	if size < 0 {
		return UploadTicket{}, EARGS
	}
	var up respUpload
	if err := a.api.call(ctx, cmdUpload{Cmd: "u", S: size, SSL: a.api.sslFlag()}, &up); err != nil {
		return UploadTicket{}, err
	}
	if up.P == "" {
		return UploadTicket{}, EBADRESP
	}
	return UploadTicket{URL: strings.TrimRight(a.api.forceScheme(up.P), "/")}, nil
}

func (a *account) FinishUpload(ctx context.Context, parent, name string, finished FinishedUpload) (Entry, error) {
	name = strings.TrimSpace(name)
	if name == "" || finished.Completion == "" {
		return Entry{}, EARGS
	}
	if len(finished.Key) != aes.BlockSize || len(finished.Nonce) != 8 || len(finished.MAC) != 8 {
		return Entry{}, EARGS
	}
	if _, err := a.lookupFolder(parent); err != nil {
		return Entry{}, err
	}
	comp := joinFileKey(finished.Key, finished.Nonce, finished.MAC)
	return a.putFile(ctx, parent, name, finished.Completion, comp)
}

func (a *account) DownloadInfo(ctx context.Context, handle string) (DownloadTicket, error) {
	n, err := a.lookup(handle)
	if err != nil {
		return DownloadTicket{}, err
	}
	if n.kind != KindFile {
		return DownloadTicket{}, EARGS
	}
	if len(n.key) != 32 {
		return DownloadTicket{}, EKEY
	}
	var res respDownload
	if err := a.api.call(ctx, cmdDownload{Cmd: "g", G: 1, N: handle, SSL: a.api.sslFlag()}, &res); err != nil {
		return DownloadTicket{}, err
	}
	if err := parseError(res.Err); err != nil {
		return DownloadTicket{}, err
	}
	if res.G == "" {
		return DownloadTicket{}, EBADRESP
	}
	return DownloadTicket{
		URL:  strings.TrimRight(a.api.forceScheme(res.G), "/"),
		Size: res.Size,
		Key:  append([]byte(nil), n.key...),
		Name: n.name,
	}, nil
}
