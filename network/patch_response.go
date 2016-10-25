package network

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Sirupsen/logrus"
	"gitlab.com/gitlab-org/gitlab-ci-multi-runner/common"
)

type TracePatchResponse struct {
	response *http.Response
	log      *logrus.Entry

	RemoteState string
	RemoteRange string
}

func (p *TracePatchResponse) CalculateNewOffset() int {
	remoteRange := strings.Split(p.RemoteRange, "-")
	newOffset, _ := strconv.Atoi(remoteRange[1])

	return newOffset
}

func (p *TracePatchResponse) UpdateState() common.UpdateState {
	if p.isNotFound() {
		return common.UpdateNotFound
	}

	if p.isAborted() {
		return common.UpdateAbort
	}

	if p.isRangeMismatched() {
		return common.UpdateRangeMismatch
	}

	if p.isSucceeded() {
		return common.UpdateSucceeded
	}

	p.log.Warningln("Appending trace to coordinator...", "failed")
	return common.UpdateFailed
}

func (p *TracePatchResponse) isSucceeded() bool {
	if p.response.StatusCode == 202 {
		p.log.Debugln("Appending trace to coordinator...", "ok")
		return true
	}

	return false
}

func (p *TracePatchResponse) isAborted() bool {
	if p.RemoteState == "canceled" || p.RemoteState == "failed" {
		p.log.Warningln("Appending trace to coordinator", "aborted")
		return true
	}

	if p.response.StatusCode == 403 {
		p.log.Errorln("Appending trace to coordinator...", "forbidden")
		return true
	}

	if p.response.StatusCode == clientError {
		p.log.Errorln("Appending trace to coordinator...", "error")
		return true
	}

	return false
}

func (p *TracePatchResponse) isRangeMismatched() bool {
	if p.response.StatusCode == 416 {
		p.log.Warningln("Appending trace to coordinator...", "range mismatch")
		return true
	}

	return false
}

func (p *TracePatchResponse) isNotFound() bool {
	if p.response.StatusCode == 404 {
		p.log.Warningln("Appending trace to coordinator...", "not-found")
		return true
	}

	return false
}

func newTracePatchResponse(response *http.Response, log *logrus.Entry) *TracePatchResponse {
	tracePatchResponse := &TracePatchResponse{
		response:    response,
		RemoteState: response.Header.Get("Build-Status"),
		RemoteRange: response.Header.Get("Range"),
	}

	tracePatchResponse.log = log.WithFields(logrus.Fields{
		"build-log":    tracePatchResponse.RemoteRange,
		"build-status": tracePatchResponse.RemoteState,
		"code":         response.StatusCode,
		"status":       response.Status,
	})

	return tracePatchResponse
}
