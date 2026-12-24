package application_test

import (
	"context"
	"sort"
	"time"

	berrors "iworkflow/internal/modules/bots/domain/errors"
	"iworkflow/internal/modules/bots/domain/models"
	"iworkflow/internal/modules/bots/domain/ports/outbound"
)

// fakeSkillStore is the in-memory skill store of one bot. It is embedded in fakeMemoryStore, which is the file of a bot.
type fakeSkillStore struct {
	skills map[string]models.Skill
	// failSkillWrite makes every skill write fail with it.
	failSkillWrite error
	// unavailable is what ListSkills reports as stored rows that no longer validate.
	unavailable []string
}

func newFakeSkillStore() *fakeSkillStore {
	return &fakeSkillStore{skills: map[string]models.Skill{}}
}

func (s *fakeSkillStore) CreateSkill(_ context.Context, skill models.Skill) error {
	if s.failSkillWrite != nil {
		return s.failSkillWrite
	}
	if _, ok := s.skills[skill.Name()]; ok {
		return berrors.ErrSkillExists
	}
	s.skills[skill.Name()] = skill
	return nil
}

func (s *fakeSkillStore) ReplaceSkill(_ context.Context, skill models.Skill) error {
	if s.failSkillWrite != nil {
		return s.failSkillWrite
	}
	if _, ok := s.skills[skill.Name()]; !ok {
		return berrors.ErrSkillNotFound
	}
	s.skills[skill.Name()] = skill
	return nil
}

func (s *fakeSkillStore) GetSkill(_ context.Context, name string) (models.Skill, error) {
	skill, ok := s.skills[name]
	if !ok {
		return models.Skill{}, berrors.ErrSkillNotFound
	}
	return skill, nil
}

func (s *fakeSkillStore) ListSkills(context.Context) ([]models.Skill, []string, error) {
	out := make([]models.Skill, 0, len(s.skills))
	for _, skill := range s.skills {
		out = append(out, skill)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out, s.unavailable, nil
}

func (s *fakeSkillStore) DeleteSkill(_ context.Context, name string) error {
	if s.failSkillWrite != nil {
		return s.failSkillWrite
	}
	if _, ok := s.skills[name]; !ok {
		return berrors.ErrSkillNotFound
	}
	delete(s.skills, name)
	return nil
}

// fakeScriptPaths records every command it judged and refuses the ones whose first element is in refuse.
type fakeScriptPaths struct {
	refuse  map[string]bool
	roots   []string
	checked [][]string
}

var _ outbound.ScriptPaths = (*fakeScriptPaths)(nil)

func (f *fakeScriptPaths) Check(root string, command []string) error {
	f.roots = append(f.roots, root)
	f.checked = append(f.checked, append([]string(nil), command...))
	if f.refuse[command[0]] {
		return berrors.ErrSkillPath
	}
	return nil
}

// GetStoredSkill returns the skill as the fake holds it, its time in the file's text form.
func (s *fakeSkillStore) GetStoredSkill(_ context.Context, name string) (outbound.StoredSkill, error) {
	skill, ok := s.skills[name]
	if !ok {
		return outbound.StoredSkill{}, berrors.ErrSkillNotFound
	}
	return outbound.StoredSkill{
		Name: skill.Name(), Description: skill.Description(), Kind: string(skill.Kind()), Instructions: skill.Instructions(),
		Command: skill.Command(), InputSchema: skill.InputSchema(), TimeoutSeconds: int64(skill.Timeout() / time.Second),
		UpdatedAt: skill.UpdatedAt().UTC().Format(time.RFC3339Nano),
	}, nil
}
