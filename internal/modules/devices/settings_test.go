package devices

import (
	"path/filepath"
	"testing"

	"google.golang.org/protobuf/proto"

	inabav1 "github.com/Alex4386/inaba/gen/inaba/v1"
	"github.com/Alex4386/inaba/internal/db"
)

func TestAgentAccessIsOnUntilSavedOff(t *testing.T) {
	g, err := db.Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	// Closed before the folder is removed: Windows will not delete a file still open.
	t.Cleanup(func() {
		if sqlDB, err := g.DB(); err == nil {
			_ = sqlDB.Close()
		}
	})
	set, err := loadSettings(g)
	if err != nil || !set.AgentAccess {
		t.Fatalf("fresh host: %v %v", set, err)
	}
	// Off with nothing else set marshals to no bytes; it must still read back off.
	data, _ := proto.Marshal(&inabav1.DevicesSettings{})
	if err := g.Save(&settingsRow{ID: "settings", Data: data}).Error; err != nil {
		t.Fatal(err)
	}
	if set, err = loadSettings(g); err != nil || set.AgentAccess {
		t.Fatalf("saved off: %v %v", set, err)
	}
}
