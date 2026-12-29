package client

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
)

// Unanswered reports an error after which nobody knows whether the server has
// carried out the request: it did not answer, or something between did. With
// the same Idempotency-Key or id it can be sent again.
func Unanswered(err error) bool {
	var gone *GoneError
	var ae *APIError
	var ue *url.Error
	var ne net.Error
	switch {
	case err == nil, errors.As(err, &gone):
		return false // that one says what to do
	case errors.As(err, &ae):
		// The daemon could not reach the host, or a gateway in front of the
		// server answered with a page of its own.
		return ae.Code == "remote_host" || ae.Status >= http.StatusBadGateway && ae.Status <= http.StatusGatewayTimeout && ae.Code == http.StatusText(ae.Status)
	}
	return errors.As(err, &ue) || errors.As(err, &ne) || errors.Is(err, context.DeadlineExceeded)
}
