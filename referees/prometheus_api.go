package referees

import (
	prometheusV1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"github.com/prometheus/common/model"
)

type prometheusAPI interface {
	prometheusV1.API
}

type prometheusValue interface{
	model.Value
}