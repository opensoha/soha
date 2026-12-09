package deliverytest

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"

	domaintest "github.com/opensoha/soha/internal/domain/deliverytest"
	"github.com/opensoha/soha/internal/platform/apperrors"
)

func TestParseJUnitReport(t *testing.T) {
	const suite = `<testsuite name="api" tests="4" failures="1" errors="1" skipped="1" time="1.25">
		<testcase name="healthy"/>
		<testcase name="assertion" time="0.02"><failure message="mismatch">assertion stack</failure></testcase>
		<testcase name="exception"><error message="exception">error stack</error></testcase>
		<testcase name="disabled"><skipped/></testcase>
	</testsuite>`
	for _, tc := range []struct{ name, document string }{
		{"single suite", suite},
		{"suite collection", "<testsuites>" + suite + "</testsuites>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, err := ParseReport(domaintest.ReportFormatJUnitXML, []byte(tc.document))
			if err != nil {
				t.Fatal(err)
			}
			if report.TotalCases != 4 || report.PassedCases != 1 || report.FailedCases != 2 ||
				report.SkippedCases != 1 || report.DurationMs != 1250 || len(report.FailureSamples) != 2 {
				t.Fatalf("unexpected report: %+v", report)
			}
			want := domaintest.FailureSample{Suite: "api", Name: "assertion", Message: "mismatch", StackTrace: "assertion stack", DurationMs: 20}
			if report.FailureSamples[0] != want {
				t.Fatalf("failure sample = %+v, want %+v", report.FailureSamples[0], want)
			}
		})
	}
}

func TestParseReportRejectsInvalidInput(t *testing.T) {
	for _, tc := range []struct{ name, format, contents, message string }{
		{"DOCTYPE", "junit_xml", "<!DOCTYPE testsuite><testsuite/>", "XML DOCTYPE/ENTITY declarations are forbidden"},
		{"mixed-case ENTITY", "junit_xml", "<!eNtItY example 'value'><testsuite/>", "XML DOCTYPE/ENTITY declarations are forbidden"},
		{"invalid XML", "junit_xml", "<testsuite>", ""},
		{"trailing root", "junit_xml", "<testsuite/><testsuite/>", ""},
		{"negative count", "soha_json", `{"totalCases": -1}`, ""},
		{"negative JUnit count", "junit_xml", `<testsuite tests="-1"/>`, ""},
		{"oversized JUnit count", "junit_xml", `<testsuite tests="2147483648"/>`, ""},
		{"forged JUnit summary", "junit_xml", `<testsuite tests="1" failures="0"><testcase><failure/></testcase></testsuite>`, "summary disagrees"},
		{"forged parent summary", "junit_xml", `<testsuites tests="2"><testsuite><testcase/></testsuite></testsuites>`, "summary disagrees"},
		{"oversized JSON count", "soha_json", `{"total":2147483648,"passed":2147483648}`, ""},
		{"inconsistent JSON counts", "soha_json", `{"total":2,"passed":3}`, ""},
		{"inconsistent JSON aliases", "soha_json", `{"total":1,"totalCases":2,"passed":2}`, "aliases disagree"},
		{"nonobject", "soha_json", "null", ""},
		{"oversized", "none", strings.Repeat("x", MaxTestReportBytes+1), ""},
		{"unknown format", "unsupported", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseReport(tc.format, []byte(tc.contents))
			if !errors.Is(err, apperrors.ErrInvalidArgument) || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("ParseReport error = %v", err)
			}
		})
	}
}

func TestParseSohaJSONReportBoundsFailureSamples(t *testing.T) {
	samples := make([]domaintest.FailureSample, MaxFailureSamples+2)
	for i := range samples {
		samples[i] = domaintest.FailureSample{Name: "failure", Message: strings.Repeat("界", 667), StackTrace: strings.Repeat("s", 2010)}
	}
	for _, tc := range []struct{ name, counts, samplesKey string }{
		{"short fields", `"total":52,"passed":0,"failed":51,"skipped":1`, "failures"},
		{"long fields", `"totalCases":52,"passedCases":0,"failedCases":51,"skippedCases":1`, "failureSamples"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			encoded, err := json.Marshal(samples)
			if err != nil {
				t.Fatal(err)
			}
			raw := `{` + tc.counts + `,"durationMs":500,"` + tc.samplesKey + `":` + string(encoded) + `}`
			got, err := ParseReport("soha_json", []byte(raw))
			if err != nil || got.TotalCases != 52 || got.FailedCases != 51 || got.SkippedCases != 1 ||
				got.PassedCases != 0 || got.DurationMs != 500 || len(got.FailureSamples) != MaxFailureSamples {
				t.Fatalf("counts, samples = %d/%d/%d/%d %dms %d samples, error = %v",
					got.TotalCases, got.FailedCases, got.SkippedCases, got.PassedCases, got.DurationMs, len(got.FailureSamples), err)
			}
			sample := got.FailureSamples[0]
			if len(sample.Message) != 1998 || !utf8.ValidString(sample.Message) || len(sample.StackTrace) != 2000 {
				t.Fatalf("unexpected sample bounds: %d/%d bytes", len(sample.Message), len(sample.StackTrace))
			}
		})
	}
}

func TestParseReportPreviewHeaders(t *testing.T) {
	const html = "<script>document.title='report'</script>"
	for _, tc := range []struct{ format, raw, preview string }{
		{"html_file", html, html},
		{"allure_dir", "archive", "<p>Allure report archive (7 bytes)</p>"},
	} {
		t.Run(tc.format, func(t *testing.T) {
			got, err := ParseReport(tc.format, []byte(tc.raw))
			contentType, csp := SafePreviewHeaders(tc.format)
			if err != nil || got.PreviewHTML != tc.preview || got.TotalCases != 0 || got.ContentType != contentType ||
				contentType != "text/html; charset=utf-8" ||
				csp != "default-src 'none'; sandbox; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'" {
				t.Fatalf("preview = %+v, CSP = %q, error = %v", got, csp, err)
			}
		})
	}
	if contentType, csp := SafePreviewHeaders("junit_xml"); contentType != "application/json; charset=utf-8" || csp != "default-src 'none'; sandbox" {
		t.Fatalf("unexpected non-HTML headers: %q, %q", contentType, csp)
	}
	if got, err := ParseReport("none", nil); err != nil || got.Format != "none" || got.TotalCases != 0 || got.ContentType != "" {
		t.Fatalf("none = %+v, error = %v", got, err)
	}
}
