package mcp

import "os"

func readFixture() (string, error) {
	b, err := os.ReadFile("testdata/draft-v1.fragment")
	return string(b), err
}
