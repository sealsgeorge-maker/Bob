package correlation

import (
	"net/http"
)

const cfRayHeader = "Cf-Ray"

// InjectCorrelationID is an HTTP middleware to generate an Correlation-ID for the incoming request,
// or extract the existing Correlation-ID from the incoming request. By default, any upstream Correlation-ID,
// passed in via the `X-Request-ID` header will be ignored. To enable this behaviour, the `WithPropagation`
// option should be passed into the options.
// Whether the Correlation-ID is generated or propagated, once inside this handler the request context
// will have a Correlation-ID associated with it.
//
// If WithAdoptCfRayHeader is enabled and X-Request-ID is not present, we will use Cf-Ray as the correlation id.
func InjectCorrelationID(h http.Handler, opts ...InboundHandlerOption) http.Handler {
	config := applyInboundHandlerOptions(opts)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parent := r.Context()

		correlationID := ""
		clientName := ""

		if config.shouldPropagate(r) {
			correlationID = r.Header.Get(propagationHeader)
			if correlationID == "" && config.adoptCfRayHeader {
				correlationID = r.Header.Get(cfRayHeader)
			}

			clientName = r.Header.Get(clientNameHeader)
		}

		if correlationID == "" {
			correlationID = SafeRandomID()
		}

		ctx := ContextWithCorrelation(parent, correlationID)

		if clientName != "" {
			ctx = ContextWithClientName(ctx, clientName)
		}

		if config.sendResponseHeader {
			// Set the response header.
			w.Header().Set(propagationHeader, correlationID)
		}

		h.ServeHTTP(w, r.WithContext(ctx))
	})
}
