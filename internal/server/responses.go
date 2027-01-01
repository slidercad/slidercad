package server

// The shapes many routes answer with, and the events of the /events stream. Types marked
// //ts:export are the source of frontend/src/lib/apiTypes.gen.ts (see tools/apitypes).

// okResponse answers a request that has nothing to report but that it was done.
//
//ts:export
type okResponse struct {
	OK bool `json:"ok"`
}

// errorResponse is the answer to every failed request.
//
//ts:export
type errorResponse struct {
	OK    bool   `json:"ok"`
	Code  string `json:"code"`
	Error string `json:"error"`
	// Traceback is Python's, when the user's model code raised.
	Traceback string `json:"traceback,omitempty"`
	// Summary is one plain sentence for a recognised geometry failure.
	Summary string `json:"summary,omitempty"`
	// Stage is "layout" when an export layout failed on parts that built, and "pull" or "push" for
	// the half of a git sync that failed.
	Stage string `json:"stage,omitempty"`
	// Output is what the model printed before it failed.
	Output string `json:"output,omitempty"`
}

// cancelledResponse answers work the user stopped, in place of what it would have reported.
//
//ts:export
type cancelledResponse struct {
	OK        bool   `json:"ok"`
	Cancelled bool   `json:"cancelled"`
	Error     string `json:"error"`
}

// pathRequest names a folder or file.
//
//ts:export
type pathRequest struct {
	Path string `json:"path"`
}

// pathEvent is the file-changed, folders-changed, presets-changed and readme-changed event. The
// path is empty when several files changed at once.
//
//ts:export
type pathEvent struct {
	Path string `json:"path"`
}

// workerErrorEvent is the worker-error event.
//
//ts:export
type workerErrorEvent struct {
	Error string `json:"error"`
}
