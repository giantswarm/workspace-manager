package v1alpha1

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestSessionDirectoriesUnderBothNames(t *testing.T) {
	at := metav1.NewTime(time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC))
	size := resource.MustParse("1Mi")
	dirs := []SessionDirectory{
		{SessionID: "a", Name: "Fix it", Creator: "you@example.com", Size: &size, Error: "permission denied"},
		{SessionID: "u", Unknown: true, CleanupTime: &at},
	}
	var s WorkspaceStatus
	s.SetSessionDirectories(dirs)
	assert.Equal(t, []DeprecatedSessionDirectory{
		{Session: "a", Name: "Fix it", Creator: "you@example.com", Size: &size, Error: "permission denied"},
		{Session: "u", Unknown: true, CleanupAfter: &at},
	}, s.Sessions)

	old := WorkspaceStatus{Sessions: s.Sessions}
	old.AdoptDeprecatedSessions()
	assert.Equal(t, dirs, old.SessionDirectories)

	s.Sessions[0].Session = "stale"
	s.AdoptDeprecatedSessions()
	assert.Equal(t, dirs, s.SessionDirectories, "the current field wins")

	s.SetSessionDirectories(nil)
	assert.Empty(t, s.SessionDirectories)
	assert.Empty(t, s.Sessions)
}
