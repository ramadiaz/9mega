package mega

import (
	"errors"
	"fmt"
)

var (
	EINTERNAL  = errors.New("mega: internal error")
	EARGS      = errors.New("mega: invalid arguments")
	EAGAIN     = errors.New("mega: try again")
	ERATELIMIT = errors.New("mega: rate limit reached")
	EBADRESP   = errors.New("mega: bad response from server")

	EFAILED  = errors.New("mega: the upload failed")
	ETOOMANY = errors.New("mega: too many concurrent addresses on this target")
	ERANGE   = errors.New("mega: range out of bounds")
	EEXPIRED = errors.New("mega: the target URL has expired")

	ENOENT              = errors.New("mega: object not found")
	ECIRCULAR           = errors.New("mega: circular linkage")
	EACCESS             = errors.New("mega: access violation")
	EEXIST              = errors.New("mega: object already exists")
	EINCOMPLETE         = errors.New("mega: incomplete resource")
	EKEY                = errors.New("mega: decryption failed")
	ESID                = errors.New("mega: invalid or expired session")
	EBLOCKED            = errors.New("mega: user blocked")
	EOVERQUOTA          = errors.New("mega: over quota")
	ETEMPUNAVAIL        = errors.New("mega: resource temporarily unavailable")
	EMACMISMATCH        = errors.New("mega: MAC verification failed")
	EBADATTR            = errors.New("mega: bad node attribute")
	ETOOMANYCONNECTIONS = errors.New("mega: too many connections")
	EWRITE              = errors.New("mega: write failed")
	EREAD               = errors.New("mega: read failed")
	EAPPKEY             = errors.New("mega: invalid application key")
	ESSL                = errors.New("mega: SSL verification failed")
	EGOINGOVERQUOTA     = errors.New("mega: not enough quota")
	EMFAREQUIRED        = errors.New("mega: multi-factor authentication required")
)

type ErrorCode int

var errorTable = map[ErrorCode]error{
	-1:  EINTERNAL,
	-2:  EARGS,
	-3:  EAGAIN,
	-4:  ERATELIMIT,
	-5:  EFAILED,
	-6:  ETOOMANY,
	-7:  ERANGE,
	-8:  EEXPIRED,
	-9:  ENOENT,
	-10: ECIRCULAR,
	-11: EACCESS,
	-12: EEXIST,
	-13: EINCOMPLETE,
	-14: EKEY,
	-15: ESID,
	-16: EBLOCKED,
	-17: EOVERQUOTA,
	-18: ETEMPUNAVAIL,
	-19: ETOOMANYCONNECTIONS,
	-20: EWRITE,
	-21: EREAD,
	-22: EAPPKEY,
	-23: ESSL,
	-24: EGOINGOVERQUOTA,
	-26: EMFAREQUIRED,
}

func parseError(code ErrorCode) error {
	if code >= 0 {
		return nil
	}
	if err, ok := errorTable[code]; ok {
		return err
	}
	return fmt.Errorf("mega: unknown error %d", int(code))
}
