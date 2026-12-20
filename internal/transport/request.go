package transport

import (
	"encoding/json/v2"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
)

var errInvalidMetric = errors.New("недопустимый формат замера")

func decodeMetric(
	body io.Reader,
	schema *openapi3.Schema,
	valueField string,
) (time.Time, float64, error) {
	var fields map[string]any
	if err := json.UnmarshalRead(body, &fields); err != nil {
		return time.Time{}, 0, errInvalidMetric
	}
	validationError := schema.VisitJSON(
		fields, openapi3.EnableFormatValidation(),
	)
	if validationError != nil {
		return time.Time{}, 0, errInvalidMetric
	}

	timestampText, hasTimestamp := fields["timestamp"].(string)
	metricValue, hasValue := fields[valueField].(float64)
	if !hasTimestamp || !hasValue {
		return time.Time{}, 0, errInvalidMetric
	}

	// time.Parse принимает только прописные T и Z
	timestamp, err := time.Parse(
		time.RFC3339, strings.ToUpper(timestampText),
	)
	if err != nil {
		return time.Time{}, 0, errInvalidMetric
	}
	return timestamp.UTC(), metricValue, nil
}
