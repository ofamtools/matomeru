package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ofam.dev/matomeru/subsystems/decks"
	"ofam.dev/matomeru/subsystems/terminal"
	"ofam.dev/matomeru/subsystems/values"
)

type deckSpawner struct {
	db       string
	launcher *terminal.PaneLauncher
	records  values.GraphReader
	creator  values.RecordCreator
}

func (s deckSpawner) Spawn(submission values.Ref, target decks.SubmitTarget) (values.Ref, error) {
	record, err := s.records.Load(submission)
	if err != nil {
		return values.Ref{}, err
	}
	// The submission is persisted before it launches a pane. Reuse its pane
	// record and launch ID if the delivery must resume after an error.
	pane := values.Ref{Kind: "pane", ID: "review-" + submission.ID}
	cwd := strings.TrimSpace(target.Cwd)
	if cwd == "" {
		cwd, err = os.Getwd()
		if err != nil {
			return values.Ref{}, err
		}
	}
	if cwd, err = filepath.Abs(cwd); err != nil {
		return values.Ref{}, err
	}
	task, _ := record.Field("task").AsRef()
	existing, err := s.records.Load(pane)
	if err != nil {
		fields := values.Map{
			"id": pane.ID, "title": record.Title(), "harness": target.Harness, "cwd": cwd,
			"runStatus": "running", "review_submission": submission,
		}
		if !task.IsZero() {
			fields["task"] = task
		}
		if _, err := s.creator.Create(pane.Kind, fields); err != nil {
			return values.Ref{}, err
		}
	} else if ref, _ := existing.Field("review_submission").AsRef(); ref != submission {
		return values.Ref{}, fmt.Errorf("pane %s belongs to another record", pane)
	}
	doc, _ := record.Field("document").AsRef()
	prompt := fmt.Sprintf("Use the mtm CLI to read dossier %s and act on Review Deck submission %s.", doc, submission)
	if note := strings.TrimSpace(target.Note); note != "" {
		prompt += "\n\n" + note
	}
	err = s.launcher.Launch(terminal.PaneLaunch{
		ID: pane.ID, Harness: target.Harness, Cwd: cwd, Prompt: prompt,
		Env: map[string]string{"MTM_DB": s.db, "MTM_TASK_ID": task.ID},
	})
	return pane, err
}
