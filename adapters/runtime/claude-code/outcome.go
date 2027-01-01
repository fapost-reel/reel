package claudecode

import (
	"strings"
	"time"

	"github.com/fapost-reel/reel/domain/executors"
	"github.com/fapost-reel/reel/domain/journal"
)

func failed(kind executors.ErrorKind, message string) executors.Result {
	return executors.Result{Status: executors.Failed, Failure: executors.Failure{Kind: kind, Message: short(message)}}
}

// outcome says how the attempt ended. No exit code is asked for it.
func (a *attempt) outcome(cancelled, late bool, until time.Time, complaint string) executors.Result {
	end := a.stream.end
	// A turn that ended well stays ended, whatever was asked of the process afterwards.
	finished := end != nil && !end.IsError
	var res executors.Result
	switch {
	case a.stopErr != nil:
		res = unproven(a.stopErr)
	case cancelled && !finished:
		res = executors.Result{Status: executors.Stopped}
	case late && !finished:
		res = failed(executors.Timeout, "the attempt ran out of its "+a.runtime.timeout().String())
	case end == nil && a.stream.junk:
		res = failed(executors.MalformedOutput, "the stream cannot be read. "+complaint)
	case end == nil:
		res = failed(executors.Crash, "the CLI ended without saying how the run ended. "+complaint)
	// A fault of the settings: a person chooses another model, and no second attempt helps.
	case end.IsError && a.stream.unoffered:
		res = failed(executors.Configuration, unofferedMessage(a.request.Executor.Model, "repeat the stage"))
	case end.IsError:
		res = failed(end.kind(), end.Result)
	default:
		res = a.collect(until)
	}
	// A turn that failed while requests were refused failed for the limit, whatever the CLI calls it.
	if end != nil && end.IsError && res.Status == executors.Failed && !a.stream.resets.IsZero() {
		switch res.Failure.Kind {
		case executors.ProviderLimit, executors.Network, executors.Unknown:
			res.Failure.Kind, res.ResetsAt = executors.ProviderLimit, a.stream.resets
		}
	}
	res.Model, res.RuntimeVersion, res.TreeHash = a.stream.model, a.stream.version, a.result.TreeHash
	res.Usage = usage(end)
	return res
}

func unproven(err error) executors.Result {
	return executors.Result{Status: executors.Undetermined, Failure: executors.Failure{
		Kind: executors.Unknown, Message: short("not every process is proved stopped: " + err.Error()),
	}}
}

// fromAPI reports a run that the provider, or the way to it, failed.
func (e *ending) fromAPI() bool {
	return e.IsError && (e.APIErrorStatus != nil || e.APIError != "" || e.TerminalReason == "api_error")
}

func (e *ending) kind() executors.ErrorKind {
	status := 0
	if e.APIErrorStatus != nil {
		status = *e.APIErrorStatus
	}
	switch {
	case status == 401 || status == 403 || e.APIError == "no_credential" || strings.HasPrefix(e.Result, "Not logged in"):
		return executors.Authentication
	case status == 429:
		return executors.ProviderLimit
	// No status: the request never got an answer.
	case status >= 500 || status == 0 && e.fromAPI():
		return executors.Network
	}
	return executors.Unknown
}

// usage is what the CLI counted. The CLI prints 0 for what it was never told, and nothing but
// zeros for a run the API failed, so neither is taken for a number.
func usage(end *ending) []journal.Measurement {
	var e ending
	if end != nil {
		e = *end
	}
	var seconds *float64
	if e.DurationMS != nil {
		s := *e.DurationMS / 1000
		seconds = &s
	}
	measure := func(metric, unit string, value *float64, how journal.Availability) journal.Measurement {
		m := journal.Measurement{Metric: metric, Unit: unit, Source: "result", MethodVersion: "1", Availability: how, Value: value}
		if end == nil || e.fromAPI() || value == nil || *value == 0 {
			m.Availability, m.Value = journal.Unavailable, nil
		}
		return m
	}
	return []journal.Measurement{
		measure("tokens.input", "token", e.Usage.Input, journal.Measured),
		measure("tokens.output", "token", e.Usage.Output, journal.Measured),
		measure("tokens.cache_read", "token", e.Usage.CacheRead, journal.Measured),
		measure("tokens.cache_write", "token", e.Usage.CacheWrite, journal.Measured),
		// The CLI reckons it from the list price; a subscription is not billed by it.
		measure("cost", "usd", e.CostUSD, journal.Estimated),
		measure("time", "s", seconds, journal.Measured),
	}
}
