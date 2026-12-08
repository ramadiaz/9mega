package services

import "app/mega"

func newDialer() mega.Dialer {
	return mega.NewDialer(mega.Options{HTTPS: true})
}
