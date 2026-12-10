package resource

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// source.kinesis.timestamp is a UTC date-time string in Terraform and Unix seconds in the API.
// These are the same two shapes the ClickHouse Cloud console accepts and converts as UTC, so a
// pipe created there reads back the way it was entered.
const (
	kinesisTimestampLayout            = "2006-01-02T15:04"
	kinesisTimestampWithSecondsLayout = "2006-01-02T15:04:05"
)

// formatKinesisTimestamp renders Unix seconds as the timestamp attribute. Seconds are written
// only when they are not zero, which keeps the documented minute format for the common case
// without losing precision for the rest.
func formatKinesisTimestamp(unixSeconds int64) string {
	t := time.Unix(unixSeconds, 0).UTC()
	if t.Second() == 0 {
		return t.Format(kinesisTimestampLayout)
	}
	return t.Format(kinesisTimestampWithSecondsLayout)
}

// parseKinesisTimestamp converts the timestamp attribute to Unix seconds. It accepts only the
// spelling formatKinesisTimestamp produces, so each point in time has one representation. The
// attribute forces replacement, so a second spelling of the same time would otherwise plan a
// destroy and recreate of the pipe whenever the configuration and the state disagreed on it.
func parseKinesisTimestamp(value string) (int64, error) {
	for _, layout := range []string{kinesisTimestampLayout, kinesisTimestampWithSecondsLayout} {
		t, err := time.Parse(layout, value)
		if err != nil {
			continue
		}
		if canonical := formatKinesisTimestamp(t.Unix()); canonical != value {
			return 0, fmt.Errorf("%q must be written as %q", value, canonical)
		}
		return t.Unix(), nil
	}
	return 0, fmt.Errorf(
		"%q is not a UTC date and time in the format 2021-01-01T00:00, or 2021-01-01T00:00:30 to include seconds",
		value,
	)
}

// kinesisTimestampFromAPI maps the API's optional Unix seconds onto the timestamp attribute.
func kinesisTimestampFromAPI(unixSeconds *int64) types.String {
	if unixSeconds == nil {
		return types.StringNull()
	}
	return types.StringValue(formatKinesisTimestamp(*unixSeconds))
}

// kinesisTimestampValidator rejects a timestamp at plan time that could not be sent to the API.
type kinesisTimestampValidator struct{}

func (kinesisTimestampValidator) Description(context.Context) string {
	return "value must be a UTC date and time in the format 2021-01-01T00:00, or 2021-01-01T00:00:30 to include seconds"
}

func (v kinesisTimestampValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (kinesisTimestampValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := parseKinesisTimestamp(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid Kinesis timestamp", err.Error())
	}
}
