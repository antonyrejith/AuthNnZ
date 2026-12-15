package management

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/go-faster/jx"

	"github.com/antonyrejith/portun/internal/api/apimw"
	"github.com/antonyrejith/portun/internal/api/mgmtgen"
	"github.com/antonyrejith/portun/internal/modules/audit"
	"github.com/antonyrejith/portun/internal/platform/db/page"
	"github.com/antonyrejith/portun/internal/platform/errs"
	"github.com/antonyrejith/portun/internal/platform/ids"
	"github.com/antonyrejith/portun/internal/platform/scope"
)

func (h *handler) SearchAuditEvents(ctx context.Context, params mgmtgen.SearchAuditEventsParams) (mgmtgen.SearchAuditEventsRes, error) {
	ctx, err := tenantOnly(ctx)
	if err != nil {
		return nil, err
	}
	q := audit.SearchQuery{
		ActorID: filter(params.ActorID), ActorType: filter(params.ActorType), TargetType: filter(params.TargetType),
		TargetID: filter(params.TargetID), Type: filter(params.Type), Category: filter(params.Category),
		Channel: filter(params.Channel), Outcome: string(params.Outcome.Or("")), RequestID: filter(params.RequestID),
		TraceID: filter(params.TraceID),
	}
	if v, ok := params.From.Get(); ok {
		q.From = v
	}
	if v, ok := params.To.Get(); ok {
		q.To = v
	}
	res, err := h.audit.Search(ctx, q, page.Request{Size: params.PageSize.Or(0), Token: params.PageToken.Or("")})
	if err != nil {
		return nil, err //nolint:wrapcheck // *errs.Error rendered by the error handler
	}
	items := make([]mgmtgen.AuditRecord, 0, len(res.Records))
	for _, r := range res.Records {
		out, err := recordOut(r)
		if err != nil {
			return nil, err
		}
		items = append(items, out)
	}
	return &mgmtgen.AuditRecordList{Items: items, NextPageToken: res.NextPageToken}, nil
}

func (h *handler) GetAuditEvent(ctx context.Context, params mgmtgen.GetAuditEventParams) (mgmtgen.GetAuditEventRes, error) {
	ctx, err := tenantOnly(ctx)
	if err != nil {
		return nil, err
	}
	id, err := apimw.ParseID[ids.AuditEventKind]("/path/event_id", string(params.EventID))
	if err != nil {
		return nil, err
	}
	rec, err := h.audit.Get(ctx, id)
	if err != nil {
		return nil, err //nolint:wrapcheck // *errs.Error rendered by the error handler
	}
	out, err := recordOut(rec)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (h *handler) ExportAuditEvents(ctx context.Context, req mgmtgen.OptAuditExportRequest, _ mgmtgen.ExportAuditEventsParams) (mgmtgen.ExportAuditEventsRes, error) {
	ctx, err := tenantOnly(ctx)
	if err != nil {
		return nil, err
	}
	var rng audit.ExportRange
	if r, ok := req.Get(); ok {
		rng.FromSeq, rng.ToSeq = uint64(r.FromSequence.Or(0)), uint64(r.ToSequence.Or(0)) //nolint:gosec // G115: the specification sets a minimum of 1
	}
	if err := checkSequences(rng.FromSeq, rng.ToSeq); err != nil {
		return nil, err
	}
	stream, err := startStream(ctx, func(w io.Writer) error { return h.audit.Export(ctx, rng, w) })
	if err != nil {
		return nil, err
	}
	return &mgmtgen.ExportAuditEventsOK{Data: stream}, nil
}

func (h *handler) VerifyAuditChain(ctx context.Context, req mgmtgen.OptAuditVerifyRequest, _ mgmtgen.VerifyAuditChainParams) (mgmtgen.VerifyAuditChainRes, error) {
	ctx, err := tenantOnly(ctx)
	if err != nil {
		return nil, err
	}
	t, err := scope.TenantFrom(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // already an *errs.Error
	}
	opts := h.verify
	if r, ok := req.Get(); ok {
		opts.FromSeq, opts.ToSeq = uint64(r.FromSequence.Or(0)), uint64(r.ToSequence.Or(0)) //nolint:gosec // G115: the specification sets a minimum of 1
		opts.From, opts.To = r.From.Or(time.Time{}), r.To.Or(time.Time{})
	}
	if err := checkSequences(opts.FromSeq, opts.ToSeq); err != nil {
		return nil, err
	}
	if !opts.From.IsZero() && !opts.To.IsZero() && !opts.To.After(opts.From) {
		return nil, errs.New(errs.CodeValidationFailed, "The request contains invalid fields.").
			WithFields(errs.FieldError{Pointer: "/to", Code: "out_of_range", Detail: "to must be after from"})
	}
	actor, _ := scope.ActorFrom(ctx)
	rep, err := audit.VerifyDatabase(ctx, h.platformURL, t.TenantID.String(), audit.Operator{ID: actor.ID, Reason: apimw.ChangeReason(ctx)}, opts)
	if err != nil {
		return nil, err //nolint:wrapcheck // *errs.Error rendered by the error handler
	}
	return verificationOut(rep), nil
}

// checkSequences rejects a range that ends before it starts.
func checkSequences(from, to uint64) error {
	if from > 0 && to > 0 && to < from {
		return errs.New(errs.CodeValidationFailed, "The request contains invalid fields.").
			WithFields(errs.FieldError{Pointer: "/to_sequence", Code: "out_of_range", Detail: "to_sequence must not be before from_sequence"})
	}
	return nil
}

func filter(o mgmtgen.OptFilter) string {
	v, _ := o.Get()
	return string(v)
}

// recordOut returns the stored record as it is: the event's JSON members are
// passed through unchanged.
func recordOut(r audit.SearchRecord) (mgmtgen.AuditRecord, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(r.Event, &m); err != nil {
		return mgmtgen.AuditRecord{}, errs.Wrap(errs.CodeInternal, err, "management api: a stored audit record is not a JSON object")
	}
	event := make(mgmtgen.AuditEventBody, len(m))
	for k, v := range m {
		event[k] = jx.Raw(v)
	}
	return mgmtgen.AuditRecord{Sequence: int64(r.Sequence), RecordedAt: r.RecordedAt, Event: event}, nil //nolint:gosec // G115: a sequence stays far below the int64 range
}

func verificationOut(r *audit.VerifyReport) *mgmtgen.AuditVerification {
	out := &mgmtgen.AuditVerification{
		Ok: r.OK(), Chain: r.Chain, FromSequence: int64(r.FromSeq), ToSequence: int64(r.ToSeq), Events: int64(r.Events), //nolint:gosec // G115: sequences stay far below the int64 range
		Checkpoints: r.Checkpoints, RetentionMarks: r.RetentionMarks, Unanchored: int64(r.Unanchored), //nolint:gosec // G115: see above
		TsaVerified: r.TSAVerified, TsaUnverified: r.TSAUnverified, KeysFromSource: r.KeysFromSource, Truncated: r.Truncated,
		Failures: make([]mgmtgen.AuditFailure, 0, len(r.Failures)),
	}
	for _, f := range r.Failures {
		failure := mgmtgen.AuditFailure{Kind: string(f.Kind), Detail: f.Detail}
		if f.Sequence > 0 {
			failure.Sequence = mgmtgen.NewOptInt64(int64(f.Sequence)) //nolint:gosec // G115: see above
		}
		if f.CheckpointID != "" {
			failure.CheckpointID = mgmtgen.NewOptString(f.CheckpointID)
		}
		out.Failures = append(out.Failures, failure)
	}
	return out
}

// stream is the body of an export while it is produced by a goroutine.
type stream struct {
	pr *io.PipeReader
}

// Read implements io.Reader. A failure of the export after the response
// started cannot become an error response; it aborts the connection instead
// (http.ErrAbortHandler: net/http closes it without a terminating chunk and
// logs nothing), so that the client cannot mistake a truncated export for a
// complete one.
func (s *stream) Read(p []byte) (int, error) {
	n, err := s.pr.Read(p)
	if err != nil && err != io.EOF { //nolint:errorlint // io.EOF is returned unwrapped by the pipe
		panic(http.ErrAbortHandler)
	}
	return n, err //nolint:wrapcheck // a pass-through reader returns the underlying error unchanged
}

// Close implements io.Closer; the generated server calls it when the
// response is done, which also stops a producer that is still writing.
func (s *stream) Close() error { return s.pr.Close() } //nolint:wrapcheck // a pass-through closer

// firstWrite tells when the producer has written its first bytes or has
// finished, whichever happens first.
type firstWrite struct {
	w    io.Writer
	once sync.Once
	ch   chan error
}

func (f *firstWrite) Write(p []byte) (int, error) {
	f.once.Do(func() { f.ch <- nil })
	return f.w.Write(p) //nolint:wrapcheck // a pass-through writer returns the underlying error unchanged
}

func (f *firstWrite) finish(err error) { f.once.Do(func() { f.ch <- err }) }

// startStream runs produce in a goroutine that writes to the returned stream.
// It returns once the first bytes are written, so that a failure before any
// data (the audit access could not be recorded, an invalid range) is still
// an error response: it then returns that error. The goroutine stops when
// the stream is closed or ctx is done.
func startStream(ctx context.Context, produce func(w io.Writer) error) (*stream, error) {
	pr, pw := io.Pipe()
	fw := &firstWrite{w: pw, ch: make(chan error, 1)}
	go func() {
		err := produce(fw)
		fw.finish(err)
		_ = pw.CloseWithError(err) // nil closes with io.EOF
	}()
	if err := <-fw.ch; err != nil {
		_ = pr.Close()
		return nil, err
	}
	// A client that goes away cancels ctx; the producer may be blocked in a
	// write nobody reads any more.
	context.AfterFunc(ctx, func() { _ = pr.CloseWithError(context.Cause(ctx)) })
	return &stream{pr: pr}, nil
}
