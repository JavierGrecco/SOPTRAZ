package bootmap

import "errors"

var ErrInvalidBCDBootPartitionMapReport = errors.New("BCD boot partition map violates its bounded read-only contract")
