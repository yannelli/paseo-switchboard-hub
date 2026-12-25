//go:build !linux

package install

import "errors"

func Updates([]string) error {
	return errors.New("unattended plugin updates require a user-owned Linux wizard installation; use the verified setup kit locally")
}
