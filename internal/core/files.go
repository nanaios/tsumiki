package core

import (
	"github.com/nanaios/tsumiki/internal/bbmodel"
	"github.com/nanaios/tsumiki/internal/export"
	"github.com/nanaios/tsumiki/internal/model"
)

// Save writes the model to disk (bbmodel, PNG textures, side file) and
// sends EventSaved.
func (d *Document) Save() error {
	d.mu.Lock()
	err := d.usableLocked()
	if err == nil {
		d.markAccessLocked(d.mgr.now())
	}
	d.mu.Unlock()
	if err != nil {
		return err
	}
	return d.save()
}

// save writes the current model. Saves are serialized, so the files on
// disk always follow the revisions in order; edits may continue meanwhile.
// It does not count as an access (the manager saves idle documents before
// unloading them).
func (d *Document) save() error {
	d.saveMu.Lock()
	defer d.saveMu.Unlock()

	d.mu.Lock()
	m, rev := d.m, d.rev
	d.mu.Unlock()

	err := d.mgr.writeModel(m)

	d.mu.Lock()
	if err == nil {
		if rev > d.savedRev {
			d.savedRev = rev
		}
		d.queueLocked(Event{Type: EventSaved}, d.mgr.now(), nil, nil)
	}
	d.mu.Unlock()
	d.after()
	if err != nil {
		d.mgr.log.Error("saving a model failed", "model", d.id, "error", err)
		return err
	}
	d.mgr.log.Info("model saved", "model", d.id, "rev", rev)
	return nil
}

// writeModel writes a model's .bbmodel, textures and side file.
func (m *Manager) writeModel(mdl *model.Model) error {
	file, err := m.ws.ModelPath(mdl.ID)
	if err != nil {
		return err
	}
	side, err := m.ws.SidePath(mdl.ID)
	if err != nil {
		return err
	}
	if err := bbmodel.Save(mdl, bbmodel.SaveOptions{File: file, SideFile: side, Paths: m.ws, WriteTextures: true}); err != nil {
		return wrapErr(err, "saving "+mdl.ID)
	}
	return nil
}

// SavedPaths returns the workspace-relative paths of the .bbmodel and the
// texture PNGs, for reporting after a save.
func (d *Document) SavedPaths() []string {
	m := d.Model()
	out := []string{}
	if file, err := d.mgr.ws.ModelPath(m.ID); err == nil {
		if rel, err := d.mgr.ws.Rel(file); err == nil {
			out = append(out, rel)
		}
	}
	for _, t := range m.Textures {
		if t.Path != "" {
			out = append(out, t.Path)
		}
	}
	return out
}

// ExportReport is the result of Document.ExportJSONReport.
type ExportReport struct {
	// Written lists the workspace-relative paths of the files written.
	Written []string
	// Skipped lists auxiliary files left alone because they exist.
	Skipped []string
	// Warnings are export warnings (hidden cubes exported anyway, faces
	// left out, ...).
	Warnings []string
}

// ExportJSON writes the Minecraft JSON files of a block or item model
// (see package export) into the workspace and returns the workspace-relative
// paths written and the auxiliary files skipped because they already exist.
// Entity models fail with NOT_IMPLEMENTED (Java export is a later phase).
func (d *Document) ExportJSON() (written, skipped []string, err error) {
	r, err := d.ExportJSONReport()
	if err != nil {
		return nil, nil, err
	}
	return r.Written, r.Skipped, nil
}

// ExportJSONReport is ExportJSON with the export warnings.
func (d *Document) ExportJSONReport() (*ExportReport, error) {
	d.mu.Lock()
	err := d.usableLocked()
	m := d.m
	d.markAccessLocked(d.mgr.now())
	d.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if m.Kind == model.KindEntity {
		return nil, model.Errf(model.CodeNotImplemented, "Java export is planned for a later version; save the .bbmodel and export Java from Blockbench for now")
	}

	d.saveMu.Lock()
	defer d.saveMu.Unlock()
	ws := d.mgr.ws
	r := &ExportReport{Written: []string{}, Skipped: []string{}}
	files, warnings, err := export.JSONModel(m, export.Target{
		ModID:     ws.Config.ModID,
		AssetsDir: ws.Config.AssetsDir,
		Exists: func(rel string) bool {
			if ws.Exists(rel) {
				r.Skipped = append(r.Skipped, rel)
				return true
			}
			return false
		},
	})
	if err != nil {
		return nil, err
	}
	r.Warnings = append([]string{}, warnings...)
	for _, f := range files {
		abs, err := ws.Resolve(f.Path)
		if err != nil {
			return nil, wrapErr(err, "exporting "+f.Path)
		}
		if err := bbmodel.WriteFileAtomic(abs, f.Data); err != nil {
			return nil, wrapErr(err, "exporting "+f.Path)
		}
		r.Written = append(r.Written, f.Path)
	}
	d.mgr.log.Info("model exported", "model", d.id, "written", r.Written, "skipped", r.Skipped)
	return r, nil
}
