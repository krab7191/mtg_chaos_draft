package middleware_test

import (
	"os"
	"testing"

	"mtg-chaos-draft/testhelper"
)

func TestMain(m *testing.M) {
	os.Exit(testhelper.Run(m))
}
