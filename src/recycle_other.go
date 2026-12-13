//go:build !windows

package main

import "errors"

func recycleBinQueryRoot(string) (int64, int64, error) {
	return 0, 0, errors.New("سلة المحذوفات بتتفضى على ويندوز بس")
}

func recycleBinEmptyRoot(string) error {
	return errors.New("سلة المحذوفات بتتفضى على ويندوز بس")
}
