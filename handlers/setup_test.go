package handlers

import (
	"os"
	"testing"

	"github.com/creever/crawler-api/netguard"
)

// The test servers listen on the loopback interface.
func TestMain(m *testing.M) {
	netguard.AllowPrivate = true
	os.Exit(m.Run())
}
