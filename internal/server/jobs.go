package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"dermaga/internal/deploy"
	"dermaga/internal/store"
)

func writeJobError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, deploy.ErrJobInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, store.ErrJobNameTaken), errors.Is(err, store.ErrTooManyJobs), errors.Is(err, deploy.ErrJobRunning), errors.Is(err, deploy.ErrAppBusy), errors.Is(err, deploy.ErrNoLiveContainer), errors.Is(err, deploy.ErrAppStopped):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "job not found")
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func jobRunInfo(r store.JobRun) JobRunInfo {
	return JobRunInfo{ID: r.ID, JobID: r.JobID, Trigger: r.Trigger, Status: r.Status, StartedAt: r.StartedAt, FinishedAt: r.FinishedAt, ExitCode: r.ExitCode, Output: r.Output}
}

func (s *Server) jobInfo(r *http.Request, j *store.Job) JobInfo {
	info := JobInfo{ID: j.ID, AppID: j.AppID, Name: j.Name, Command: j.Command, Schedule: j.Schedule, TimeLimitSec: j.TimeLimitSec, CreatedAt: j.CreatedAt, UpdatedAt: j.UpdatedAt}
	if runs, err := s.cfg.Store.ListJobRuns(r.Context(), j.ID); err == nil && len(runs) > 0 {
		last := jobRunInfo(runs[0])
		info.LastRun = &last
	}
	return info
}

func decodeJobRequest(w http.ResponseWriter, r *http.Request) (deploy.JobSpec, bool) {
	var req JobRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return deploy.JobSpec{}, false
	}
	return deploy.JobSpec{Name: req.Name, Command: req.Command, Schedule: req.Schedule, TimeLimitSec: req.TimeLimitSec}, true
}

func (s *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	app, ok := s.loadAppForRequest(w, r)
	if !ok {
		return
	}
	jobs, err := s.cfg.Store.ListJobs(r.Context(), app.ID)
	if err != nil {
		writeJobError(w, err)
		return
	}
	resp := JobsResponse{ServerTimeZone: s.cfg.Deploy.ServerTimeZone(r.Context()), Jobs: make([]JobInfo, 0, len(jobs))}
	next := s.cfg.Deploy.NextJobRuns(r.Context(), jobs, resp.ServerTimeZone)
	for i := range jobs {
		info := s.jobInfo(r, &jobs[i])
		info.NextRunAt = next[jobs[i].ID]
		resp.Jobs = append(resp.Jobs, info)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	app, ok := s.loadAppForRequest(w, r)
	if !ok {
		return
	}
	spec, ok := decodeJobRequest(w, r)
	if !ok {
		return
	}
	j, err := s.cfg.Deploy.CreateJob(r.Context(), app.ID, spec)
	if err != nil {
		writeJobError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.jobInfo(r, j))
}

func (s *Server) handleUpdateJob(w http.ResponseWriter, r *http.Request) {
	spec, ok := decodeJobRequest(w, r)
	if !ok {
		return
	}
	j, err := s.cfg.Deploy.UpdateJob(r.Context(), r.PathValue("id"), spec)
	if err != nil {
		writeJobError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.jobInfo(r, j))
}

func (s *Server) handleDeleteJob(w http.ResponseWriter, r *http.Request) {
	if err := s.cfg.Deploy.DeleteJob(r.Context(), r.PathValue("id")); err != nil {
		writeJobError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// handleRunJob is Run now (JOB-4): the run starts in the background and shows in the job's runs.
func (s *Server) handleRunJob(w http.ResponseWriter, r *http.Request) {
	run, err := s.cfg.Deploy.RunJob(r.Context(), r.PathValue("id"), store.JobTriggerManual)
	if err != nil {
		writeJobError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, jobRunInfo(*run))
}

func (s *Server) handleListJobRuns(w http.ResponseWriter, r *http.Request) {
	page, err := parsePagination(r, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := s.cfg.Store.GetJob(r.Context(), r.PathValue("id")); err != nil {
		writeJobError(w, err)
		return
	}
	runs, total, err := s.cfg.Store.ListJobRunsPage(r.Context(), r.PathValue("id"), page.Limit, page.Offset)
	if err != nil {
		writeJobError(w, err)
		return
	}
	out := make([]JobRunInfo, 0, len(runs))
	for _, x := range runs {
		out = append(out, jobRunInfo(x))
	}
	writeJSON(w, http.StatusOK, JobRunsResponse{
		Runs:   out,
		Total:  total,
		Limit:  page.Limit,
		Offset: page.Offset,
	})
}
