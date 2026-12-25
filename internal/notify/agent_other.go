//go:build !darwin

package notify

func installAgent() error {
	return nil
}
