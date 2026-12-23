//go:build !unix

package replapi

func runSignalHelper(string) int { return 2 }
