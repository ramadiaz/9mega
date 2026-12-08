package mega

import "encoding/json"

type cmdPrelogin struct {
	Cmd  string `json:"a"`
	User string `json:"user"`
}

type respPrelogin struct {
	Version int    `json:"v"`
	Salt    string `json:"s"`
}

type cmdLogin struct {
	Cmd        string `json:"a"`
	User       string `json:"user"`
	Handle     string `json:"uh"`
	SessionKey string `json:"sek,omitempty"`
	Mfa        string `json:"mfa,omitempty"`
}

type respLogin struct {
	Tsid  string `json:"tsid"`
	Csid  string `json:"csid"`
	Privk string `json:"privk"`
	Key   string `json:"k"`
	U     string `json:"u"`
}

type cmdSimple struct {
	Cmd string `json:"a"`
}

type respUser struct {
	U     string `json:"u"`
	Email string `json:"email"`
}

type cmdQuota struct {
	Cmd  string `json:"a"`
	Strg int    `json:"strg"`
	Xfer int    `json:"xfer"`
	Pro  int    `json:"pro"`
	V    int    `json:"v"`
}

type respQuota struct {
	Mstrg  uint64 `json:"mstrg"`
	Cstrg  uint64 `json:"cstrg"`
	Mxfer  uint64 `json:"mxfer"`
	Caxfer uint64 `json:"caxfer"`
	Csxfer uint64 `json:"csxfer"`
	Utype  int    `json:"utype"`
}

type cmdFiles struct {
	Cmd string `json:"a"`
	C   int    `json:"c"`
}

type fsNode struct {
	Hash   string          `json:"h"`
	Parent string          `json:"p"`
	User   string          `json:"u"`
	T      int             `json:"t"`
	Attr   string          `json:"a"`
	Key    string          `json:"k"`
	Ts     int64           `json:"ts"`
	Sz     int64           `json:"s"`
	Ph     json.RawMessage `json:"ph"`
	L      json.RawMessage `json:"l"`
}

type shareKeyEntry struct {
	Hash string `json:"h"`
	Key  string `json:"k"`
}

type phEntry struct {
	H  string `json:"h"`
	Ph string `json:"ph"`
	D  int    `json:"d"`
}

type respFiles struct {
	F  []fsNode        `json:"f"`
	Ok json.RawMessage `json:"ok"`
	Ph json.RawMessage `json:"ph"`
	Sn string          `json:"sn"`
}

type respPut struct {
	F []fsNode `json:"f"`
}

type cmdDownload struct {
	Cmd string `json:"a"`
	G   int    `json:"g"`
	N   string `json:"n"`
	SSL int    `json:"ssl,omitempty"`
}

type respDownload struct {
	G    string    `json:"g"`
	Size int64     `json:"s"`
	Attr string    `json:"at"`
	Err  ErrorCode `json:"e"`
}

type cmdUpload struct {
	Cmd string `json:"a"`
	S   int64  `json:"s"`
	SSL int    `json:"ssl,omitempty"`
}

type respUpload struct {
	P string `json:"p"`
}

type putNode struct {
	H  string `json:"h,omitempty"`
	P  string `json:"p,omitempty"`
	Ph string `json:"ph,omitempty"`
	T  int    `json:"t"`
	A  string `json:"a"`
	K  string `json:"k"`
}

type cmdPut struct {
	Cmd string    `json:"a"`
	T   string    `json:"t"`
	N   []putNode `json:"n"`
	SM  int       `json:"sm,omitempty"`
	V   int       `json:"v,omitempty"`
	Cr  []any     `json:"cr,omitempty"`
}

type cmdMove struct {
	Cmd string `json:"a"`
	N   string `json:"n"`
	T   string `json:"t"`
}

type cmdSetAttr struct {
	Cmd  string `json:"a"`
	N    string `json:"n"`
	Attr string `json:"at"`
}

type cmdDelete struct {
	Cmd string `json:"a"`
	N   string `json:"n"`
}

type cmdLink struct {
	Cmd string `json:"a"`
	N   string `json:"n"`
	D   int    `json:"d,omitempty"`
}

type shareTarget struct {
	U string `json:"u"`
	R any    `json:"r"`
}

type cmdShare struct {
	Cmd string        `json:"a"`
	N   string        `json:"n"`
	S   []shareTarget `json:"s"`
	Ok  string        `json:"ok,omitempty"`
	Ha  string        `json:"ha"`
	Cr  []any         `json:"cr,omitempty"`
}

type respShare struct {
	R []int `json:"r"`
}

type scResponse struct {
	W  string            `json:"w"`
	Sn string            `json:"sn"`
	A  []json.RawMessage `json:"a"`
}

type scEvent struct {
	Cmd string `json:"a"`
	T   struct {
		F []fsNode `json:"f"`
	} `json:"t"`
	N     string          `json:"n"`
	H     string          `json:"h"`
	At    string          `json:"at"`
	Ts    int64           `json:"ts"`
	Moved int             `json:"m"`
	U     string          `json:"u"`
	R     json.RawMessage `json:"r"`
	Ok    string          `json:"ok"`
	Ph    string          `json:"ph"`
	D     int             `json:"d"`
}
