package store

import (
	"time"

	"gorm.io/gorm/clause"
)

// AgentReach is one level of a host's access list for its agents' tools (inaba.v1.AgentReach): the host's own
// (Scope ""), a project's ("p:" and its id) or a thread's ("t:" and its id).
type AgentReach struct {
	HostID string `gorm:"primaryKey"`
	Scope  string `gorm:"primaryKey"`
	// Targets is the marshaled []inaba.v1.ReachTarget, as JSON.
	Targets string
	AnyHost bool
	Auto    bool
	// SetBy is the account the agents act as.
	SetBy     string `gorm:"index"`
	UpdatedAt time.Time
}

// AgentReaches lists a host's access lists, every level.
func (s *Store) AgentReaches(hostID string) ([]AgentReach, error) {
	var rows []AgentReach
	return rows, s.db.Where("host_id = ?", hostID).Find(&rows).Error
}

// SetAgentReach saves a level's access list, over whatever it had.
func (s *Store) SetAgentReach(r *AgentReach) error {
	r.UpdatedAt = time.Now()
	return s.db.Clauses(clause.OnConflict{UpdateAll: true}).Create(r).Error
}

// DeleteAgentReach clears a level, which then follows the one below.
func (s *Store) DeleteAgentReach(hostID, scope string) error {
	return s.db.Where("host_id = ? AND scope = ?", hostID, scope).Delete(&AgentReach{}).Error
}
