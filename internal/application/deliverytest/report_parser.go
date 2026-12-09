package deliverytest

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"unicode/utf8"

	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

const MaxTestReportBytes = 4 * 1024 * 1024
const MaxFailureSamples = 50

func ParseReport(format string, raw []byte) (ParsedReport, error) {
	if len(raw) > MaxTestReportBytes {
		return ParsedReport{}, fmt.Errorf("%w: test report exceeds %d bytes", apperrors.ErrInvalidArgument, MaxTestReportBytes)
	}
	report := ParsedReport{Format: format}
	var err error
	switch format {
	case domaintest.ReportFormatNone:
		return report, nil
	case domaintest.ReportFormatSohaJSON:
		err = parseJSONReport(raw, &report)
	case domaintest.ReportFormatJUnitXML:
		err = parseJUnitReport(raw, &report)
	case domaintest.ReportFormatHTMLFile:
		report.PreviewHTML = string(raw)
	case domaintest.ReportFormatAllureDir:
		report.PreviewHTML = fmt.Sprintf("<p>Allure report archive (%d bytes)</p>", len(raw))
	default:
		return ParsedReport{}, fmt.Errorf("%w: unsupported test report format %q", apperrors.ErrInvalidArgument, format)
	}
	if err != nil {
		return ParsedReport{}, fmt.Errorf("%w: %v", apperrors.ErrInvalidArgument, err)
	}
	report.ContentType, _ = SafePreviewHeaders(format)
	return report, nil
}

func SafePreviewHeaders(format string) (contentType, csp string) {
	switch format {
	case domaintest.ReportFormatHTMLFile, domaintest.ReportFormatAllureDir:
		return "text/html; charset=utf-8", "default-src 'none'; sandbox; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'"
	default:
		return "application/json; charset=utf-8", "default-src 'none'; sandbox"
	}
}

func parseJSONReport(raw []byte, report *ParsedReport) error {
	type counts struct {
		Total   *int `json:"total"`
		Passed  *int `json:"passed"`
		Failed  *int `json:"failed"`
		Skipped *int `json:"skipped"`
	}
	var input *struct {
		counts
		TotalCases     *int                       `json:"totalCases"`
		PassedCases    *int                       `json:"passedCases"`
		FailedCases    *int                       `json:"failedCases"`
		SkippedCases   *int                       `json:"skippedCases"`
		DurationMs     int64                      `json:"durationMs"`
		Failures       []domaintest.FailureSample `json:"failures"`
		FailureSamples []domaintest.FailureSample `json:"failureSamples"`
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		return err
	}
	if input == nil {
		return errors.New("test report must be a JSON object")
	}
	for _, field := range []struct {
		count       *int
		long, short *int
	}{
		{&report.TotalCases, input.TotalCases, input.Total},
		{&report.PassedCases, input.PassedCases, input.Passed},
		{&report.FailedCases, input.FailedCases, input.Failed},
		{&report.SkippedCases, input.SkippedCases, input.Skipped},
	} {
		if field.long != nil && field.short != nil && *field.long != *field.short {
			return errors.New("test report count aliases disagree")
		}
		*field.count = reportCount(field.long, reportCount(field.short, 0))
	}
	report.DurationMs = input.DurationMs
	if report.DurationMs < 0 {
		return errors.New("test report duration must be non-negative")
	}
	if err := validateReportCounts(report.TotalCases, report.PassedCases, report.FailedCases, report.SkippedCases); err != nil {
		return err
	}
	samples := input.FailureSamples
	if samples == nil {
		samples = input.Failures
	}
	for _, sample := range samples[:min(len(samples), MaxFailureSamples)] {
		report.FailureSamples = append(report.FailureSamples, boundedFailureSample(sample))
	}
	return nil
}

type junitSuite struct {
	XMLName  xml.Name
	Name     string       `xml:"name,attr"`
	Tests    *int         `xml:"tests,attr"`
	Failures *int         `xml:"failures,attr"`
	Errors   *int         `xml:"errors,attr"`
	Skipped  *int         `xml:"skipped,attr"`
	Time     *float64     `xml:"time,attr"`
	Suites   []junitSuite `xml:"testsuite"`
	Cases    []junitCase  `xml:"testcase"`
}

type junitCase struct {
	ClassName string        `xml:"classname,attr"`
	Name      string        `xml:"name,attr"`
	Time      float64       `xml:"time,attr"`
	Failure   *junitFailure `xml:"failure"`
	Error     *junitFailure `xml:"error"`
	Skipped   *struct{}     `xml:"skipped"`
}

type junitFailure struct {
	Message string `xml:"message,attr"`
	Detail  string `xml:",chardata"`
}

func parseJUnitReport(raw []byte, report *ParsedReport) error {
	if err := validateJUnitDocument(raw); err != nil {
		return err
	}
	var root junitSuite
	if err := xml.Unmarshal(raw, &root); err != nil {
		return err
	}
	stats, err := root.summarize(report)
	if err != nil {
		return err
	}
	report.TotalCases, report.FailedCases, report.SkippedCases = stats.total, stats.failures+stats.errors, stats.skipped
	report.PassedCases = stats.total - report.FailedCases - stats.skipped
	report.DurationMs, err = junitDuration(stats.seconds)
	return err
}

func validateJUnitDocument(raw []byte) error {
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	depth, roots := 0, 0
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		switch token := token.(type) {
		case xml.Directive:
			directive := strings.ToUpper(string(token))
			if strings.Contains(directive, "DOCTYPE") || strings.Contains(directive, "ENTITY") {
				return errors.New("XML DOCTYPE/ENTITY declarations are forbidden")
			}
		case xml.StartElement:
			if depth == 0 {
				roots++
				if token.Name.Local != "testsuite" && token.Name.Local != "testsuites" {
					return errors.New("JUnit report requires a testsuite or testsuites root")
				}
			}
			depth++
		case xml.EndElement:
			depth--
		case xml.CharData:
			if depth == 0 && len(bytes.TrimSpace(token)) != 0 {
				return errors.New("unexpected text outside JUnit report root")
			}
		}
	}
	if roots != 1 {
		return errors.New("JUnit report requires one root element")
	}
	return nil
}

type junitStats struct {
	total, failures, errors, skipped int
	seconds                          float64
}

func (s junitSuite) summarize(report *ParsedReport) (junitStats, error) {
	stats := junitStats{total: len(s.Cases)}
	for _, c := range s.Cases {
		if err := c.summarize(s.Name, &stats, report); err != nil {
			return stats, err
		}
	}
	for _, child := range s.Suites {
		next, err := child.summarize(report)
		if err != nil {
			return stats, err
		}
		if next.total > math.MaxInt32-stats.total {
			return stats, errors.New("JUnit report count overflows")
		}
		stats.total += next.total
		stats.failures += next.failures
		stats.errors += next.errors
		stats.skipped += next.skipped
		stats.seconds += next.seconds
	}
	for _, field := range []struct {
		attribute *int
		count     *int
	}{
		{s.Tests, &stats.total}, {s.Failures, &stats.failures},
		{s.Errors, &stats.errors}, {s.Skipped, &stats.skipped},
	} {
		if field.attribute == nil {
			continue
		}
		if (len(s.Cases) > 0 || len(s.Suites) > 0) && *field.attribute != *field.count {
			return stats, errors.New("JUnit report summary disagrees with its test cases or child suites")
		}
		*field.count = *field.attribute
	}
	if err := validateJUnitCounts(stats); err != nil {
		return stats, err
	}
	if s.Time != nil {
		stats.seconds = *s.Time
	}
	_, err := junitDuration(stats.seconds)
	return stats, err
}

func validateJUnitCounts(stats junitStats) error {
	if min(stats.failures, stats.errors, stats.skipped) < 0 || max(stats.failures, stats.errors, stats.skipped) > math.MaxInt32 ||
		int64(stats.failures)+int64(stats.errors)+int64(stats.skipped) > int64(stats.total) {
		return errors.New("JUnit report counts are inconsistent")
	}
	failed := stats.failures + stats.errors
	return validateReportCounts(stats.total, stats.total-failed-stats.skipped, failed, stats.skipped)
}

func validateReportCounts(total, passed, failed, skipped int) error {
	if min(total, passed, failed, skipped) < 0 || max(total, passed, failed, skipped) > math.MaxInt32 ||
		int64(passed)+int64(failed)+int64(skipped) != int64(total) {
		return errors.New("test report counts are inconsistent or outside the int32 range")
	}
	return nil
}

func (c junitCase) summarize(suite string, stats *junitStats, report *ParsedReport) error {
	durationMs, err := junitDuration(c.Time)
	if err != nil {
		return err
	}
	stats.seconds += c.Time
	failure := c.Failure
	switch {
	case c.Error != nil:
		stats.errors++
		failure = c.Error
	case c.Failure != nil:
		stats.failures++
	case c.Skipped != nil:
		stats.skipped++
	}
	if failure != nil && len(report.FailureSamples) < MaxFailureSamples {
		if suite == "" {
			suite = c.ClassName
		}
		report.FailureSamples = append(report.FailureSamples, boundedFailureSample(domaintest.FailureSample{
			Suite: suite, Name: c.Name, Message: failure.Message, StackTrace: strings.TrimSpace(failure.Detail), DurationMs: durationMs,
		}))
	}
	return nil
}

func reportCount(value *int, fallback int) int {
	if value != nil {
		return *value
	}
	return fallback
}

func junitDuration(seconds float64) (int64, error) {
	ms := math.Round(seconds * 1000)
	if math.IsNaN(ms) || seconds < 0 || ms >= float64(math.MaxInt64) {
		return 0, errors.New("JUnit report duration is out of range")
	}
	return int64(ms), nil
}

func boundedFailureSample(sample domaintest.FailureSample) domaintest.FailureSample {
	sample.Suite = boundedSampleText(sample.Suite)
	sample.Name = boundedSampleText(sample.Name)
	sample.Message = boundedSampleText(sample.Message)
	sample.StackTrace = boundedSampleText(sample.StackTrace)
	return sample
}

func boundedSampleText(value string) string {
	const maxBytes = 2000
	if len(value) <= maxBytes {
		return value
	}
	end := maxBytes
	for !utf8.RuneStart(value[end]) {
		end--
	}
	return value[:end]
}
