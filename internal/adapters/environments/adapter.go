package environments

import "errors"

var ErrUnavailable = errors.New("environment adapter unavailable: M5 provisioning not implemented")

type Adapter struct{}

// New fails closed until approved typed provisioning is implemented.
func New() (*Adapter, error) { return nil, ErrUnavailable }
