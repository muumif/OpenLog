package export

import (
	"bufio"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/muumif/openlog/internal/band"
	"github.com/muumif/openlog/internal/contest"
	"github.com/muumif/openlog/internal/macro"
	"github.com/muumif/openlog/internal/qso"
)

// ADIFVersion is the ADIF specification version written.
const ADIFVersion = "3.1.5"

// appField prefixes the application-defined ADIF fields that carry what
// standard fields cannot (exchange parts, station, points, multipliers).
const appField = "APP_OPENLOG_"

// adifKey is one ADIF_KEYS=FIELD;value-template[;condition...] entry.
type adifKey struct {
	field string
	value string
	conds []contest.Condition
}

func parseADIFKeys(lines []string) []adifKey {
	var out []adifKey
	for _, l := range lines {
		p := strings.Split(l, ";")
		if len(p) < 2 {
			continue
		}
		k := adifKey{field: strings.ToUpper(p[0]), value: p[1]}
		for _, c := range p[2:] {
			if cond, err := contest.ParseCondition(c); err == nil {
				k.conds = append(k.conds, cond)
			}
		}
		out = append(out, k)
	}
	return out
}

// WriteADIF writes all QSOs as ADIF.
func WriteADIF(w io.Writer, c *Context) error {
	bw := bufio.NewWriter(w)
	now := c.now()
	fmt.Fprintf(bw, "Log exported from %s v%s at %s\r\n", ProgramName, ProgramVersion, now.Format("2006-01-02 15:04:05")+"Z")
	if c.Def != nil {
		fmt.Fprintf(bw, "Contest: %s\r\n", c.Def.Name())
	}
	writeField(bw, "ADIF_VER", ADIFVersion)
	writeField(bw, "PROGRAMID", ProgramName)
	writeField(bw, "PROGRAMVERSION", ProgramVersion)
	writeField(bw, "CREATED_TIMESTAMP", now.Format("20060102 150405"))
	bw.WriteString("<EOH>\r\n")
	var keys []adifKey
	contestID := ""
	general := c.Def != nil && c.Def.General() // no contest fields; NAME, COMMENT … from ADIF_KEYS
	if c.Def != nil {
		keys = parseADIFKeys(c.Def.All("ADIF_KEYS"))
		contestID = c.Def.GetDefault("LIVESCORE_CONTEST_NAME", strings.ReplaceAll(c.Def.Get("CABRILLO_CONTEST_NAME"), "{MODE}", ""))
	}
	st := c.Engine.Station()
	for _, q := range c.sorted() {
		writeField(bw, "CALL", strings.ToUpper(q.Call))
		writeField(bw, "QSO_DATE", q.Time.UTC().Format("20060102"))
		writeField(bw, "TIME_ON", q.Time.UTC().Format("150405"))
		if b, ok := band.ByName(q.Band); ok {
			writeField(bw, "BAND", b.ADIF)
		}
		if q.FreqKHz > 0 {
			writeField(bw, "FREQ", strconv.FormatFloat(q.FreqKHz/1000, 'f', 5, 64))
		}
		mode, sub := adifMode(q.Mode)
		writeField(bw, "MODE", mode)
		writeField(bw, "SUBMODE", sub)
		vars := c.Engine.Vars(q)
		rst, _ := vars("rst")
		rstRcvd, _ := vars("rst_rcvd")
		writeField(bw, "RST_SENT", rst)
		writeField(bw, "RST_RCVD", rstRcvd)
		if !general {
			if q.Nr > 0 {
				writeField(bw, "STX", strconv.Itoa(q.Nr))
			}
			writeField(bw, "SRX_STRING", strings.TrimSpace(strings.Join([]string{q.Rcvd, q.RecInfo, q.RecInfo2, q.RecInfo3}, " ")))
		}
		writeField(bw, "STATION_CALLSIGN", strings.ToUpper(st.Call))
		writeField(bw, "OPERATOR", strings.ToUpper(q.Operator))
		writeField(bw, "MY_GRIDSQUARE", strings.ToUpper(st.Grid))
		if !general {
			writeField(bw, "CONTEST_ID", strings.TrimSuffix(contestID, "-"))
		}
		if q.Calc.CQZone != "" {
			writeField(bw, "CQZ", q.Calc.CQZone)
		}
		if q.Calc.ITUZone != "" {
			writeField(bw, "ITUZ", q.Calc.ITUZone)
		}
		for _, name := range qso.ExchangeFields {
			writeField(bw, appField+name, q.Exchange(name))
		}
		writeField(bw, appField+"STN", q.Stn)
		writeField(bw, appField+"STNID", q.OriginStnID)
		if q.Nr > 0 {
			writeField(bw, appField+"NR", strconv.Itoa(q.Nr))
		}
		writeField(bw, appField+"POINTS", strconv.FormatFloat(q.Calc.Points, 'f', -1, 64))
		for i, m := range q.Calc.Mults {
			writeField(bw, appField+"MULT"+strconv.Itoa(i+1), m)
		}
		if q.XQSO {
			writeField(bw, appField+"XQSO", "Y")
		}
		for _, k := range keys {
			ok := true
			for _, cond := range k.conds {
				if !c.Engine.EvalCondition(cond, q) {
					ok = false
					break
				}
			}
			if ok {
				writeField(bw, k.field, evalADIFValue(k.value, vars))
			}
		}
		bw.WriteString("<EOR>\r\n")
	}
	return bw.Flush()
}

// evalADIFValue evaluates a template such as `$SERIAL+" "+$EXCHANGE`.
func evalADIFValue(tpl string, vars macro.Resolver) string {
	var b strings.Builder
	for _, part := range strings.Split(tpl, "+") {
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, `"`) && strings.HasSuffix(part, `"`) && len(part) >= 2 {
			b.WriteString(part[1 : len(part)-1])
			continue
		}
		b.WriteString(macro.Expand(part, vars))
	}
	return b.String()
}

func writeField(w *bufio.Writer, name, value string) {
	if value == "" {
		return
	}
	fmt.Fprintf(w, "<%s:%d>%s ", name, len(value), value)
}

// adifMode maps a log mode to ADIF MODE and SUBMODE.
func adifMode(m string) (string, string) {
	switch up := strings.ToUpper(m); up {
	case "USB", "LSB":
		return "SSB", up
	case "FT4":
		return "MFSK", "FT4"
	case "JS8":
		return "MFSK", "JS8"
	case "PSK31", "PSK63", "PSK125", "BPSK":
		return "PSK", up
	case "":
		return "", ""
	default:
		return up, ""
	}
}

var adifFieldRe = regexp.MustCompile(`(?i)<([A-Z0-9_]+):(\d+)(?::[A-Z])?>`)

// ReadADIF parses ADIF records into QSOs. Unknown records are skipped and
// reported through problems.
func ReadADIF(r io.Reader) (qsos []*qso.QSO, problems []string, err error) {
	return ReadADIFFields(r, nil)
}

// ReadADIFFields is ReadADIF that also fills exchange fields from ADIF
// fields: fill maps an ADIF field (NAME) to an exchange field (RCVD).
// OpenLog's own APP_ fields still come first, and a mapped field beats
// SRX_STRING.
func ReadADIFFields(r io.Reader, fill map[string]string) (qsos []*qso.QSO, problems []string, err error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, nil, err
	}
	text := string(data)
	if i := strings.Index(asciiUpper(text), "<EOH>"); i >= 0 {
		text = text[i+5:]
	}
	for _, rec := range splitRecords(text) {
		fields := parseADIFRecord(rec)
		if len(fields) == 0 {
			continue
		}
		q, err := adifToQSO(fields)
		if err != nil {
			problems = append(problems, "skipped a record: "+err.Error())
			continue
		}
		for adifName, name := range fill {
			if v := strings.TrimSpace(fields[adifName]); v != "" && fields[appField+name] == "" {
				if p := q.ExchangeRef(name); p != nil {
					*p = v
				}
			}
		}
		qsos = append(qsos, q)
	}
	return qsos, problems, nil
}

// asciiUpper is s with a–z in upper case and every other byte as it is, so
// that positions in it are positions in s. strings.ToUpper changes the
// length of text that is not UTF-8, as many ADIF files are not.
func asciiUpper(s string) string {
	b := []byte(s)
	for i, c := range b {
		if 'a' <= c && c <= 'z' {
			b[i] = c - 'a' + 'A'
		}
	}
	return string(b)
}

// toUTF8 is a field's value: text that is not UTF-8 is taken as Latin-1.
func toUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	r := make([]rune, len(s))
	for i := range len(s) {
		r[i] = rune(s[i])
	}
	return string(r)
}

func splitRecords(text string) []string {
	var out []string
	up := asciiUpper(text)
	for {
		i := strings.Index(up, "<EOR>")
		if i < 0 {
			if strings.TrimSpace(text) != "" {
				out = append(out, text)
			}
			return out
		}
		out = append(out, text[:i])
		text, up = text[i+5:], up[i+5:]
	}
}

func parseADIFRecord(rec string) map[string]string {
	fields := map[string]string{}
	for _, m := range adifFieldRe.FindAllStringSubmatchIndex(rec, -1) {
		name := strings.ToUpper(rec[m[2]:m[3]])
		n, err := strconv.Atoi(rec[m[4]:m[5]])
		start := m[1]
		if err != nil || n > len(rec)-start {
			n = len(rec) - start
		}
		fields[name] = toUTF8(rec[start : start+n])
	}
	return fields
}

func adifToQSO(f map[string]string) (*qso.QSO, error) {
	call := strings.ToUpper(strings.TrimSpace(f["CALL"]))
	if call == "" {
		return nil, fmt.Errorf("missing CALL")
	}
	t, err := time.Parse("20060102 150405", f["QSO_DATE"]+" "+padTime(f["TIME_ON"]))
	if err != nil {
		return nil, fmt.Errorf("%s: bad date/time", call)
	}
	q := &qso.QSO{Call: call, Time: t.UTC(), Operator: f["OPERATOR"]}
	if fr, err := strconv.ParseFloat(f["FREQ"], 64); err == nil {
		q.FreqKHz = fr * 1000
	}
	if b, ok := band.FromKHz(q.FreqKHz); ok {
		q.Band = b.Name
	} else {
		for _, b := range band.All {
			if strings.EqualFold(b.ADIF, f["BAND"]) {
				q.Band = b.Name
			}
		}
	}
	q.Mode = strings.ToUpper(f["MODE"])
	if sub := strings.ToUpper(f["SUBMODE"]); sub != "" && (q.Mode == "SSB" || q.Mode == "MFSK") {
		if q.Mode == "MFSK" {
			q.Mode = sub
		} else {
			q.Mode = "SSB"
		}
	}
	q.RST, q.RSTRcvd = f["RST_SENT"], f["RST_RCVD"]
	app := func(name string) string { return f[appField+name] }
	q.Nr, _ = strconv.Atoi(firstNonEmpty(app("NR"), f["STX"]))
	q.Rcvd = firstNonEmpty(app("RCVD"), f["SRX_STRING"], f["SRX"])
	q.RecInfo, q.RecInfo2, q.RecInfo3 = app("RECINFO"), app("RECINFO2"), app("RECINFO3")
	q.Stn, q.OriginStnID = app("STN"), app("STNID")
	q.XQSO = strings.EqualFold(app("XQSO"), "Y")
	if _, isN1MM := f["APP_N1MM_EXCHANGE1"]; isN1MM && q.Rcvd == "" {
		q.Rcvd = f["APP_N1MM_EXCHANGE1"]
	}
	return q, nil
}

func padTime(t string) string {
	for len(t) < 6 {
		t += "0"
	}
	return t[:6]
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}
