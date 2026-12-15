package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	sm "github.com/grafana/synthetic-monitoring-agent/pkg/pb/synthetic_monitoring"
	smapi "github.com/grafana/synthetic-monitoring-api-go-client"
	"github.com/grafana/synthetic-monitoring-api-go-client/model"
	"github.com/urfave/cli/v2"
)

func getCommonCheckFlags() []cli.Flag {
	const defaultFrequency = 60 * time.Second
	const defaultTimeout = 5 * time.Second

	return []cli.Flag{
		&cli.DurationFlag{
			Name:  "frequency",
			Usage: "frequency of the check",
			Value: defaultFrequency,
		},
		&cli.DurationFlag{
			Name:  "timeout",
			Usage: "timeout of the check",
			Value: defaultTimeout,
		},
		&cli.StringFlag{
			Name:     "job",
			Usage:    "job of the check",
			Required: true,
		},
		&cli.StringFlag{
			Name:     "target",
			Usage:    "target of the check",
			Required: true,
		},
		&cli.BoolFlag{
			Name:  "enabled",
			Usage: "whether the check is enabled",
			Value: true,
		},
		&cli.StringSliceFlag{
			Name:  "probes",
			Usage: "names or IDs of the probes where this check should run",
			Value: cli.NewStringSlice("all"),
		},
		&cli.StringFlag{
			Name:  "folder-uid",
			Usage: "UID of the Grafana folder to associate with the check",
		},
	}
}

func GetCheckCommands(cc ChecksClient) cli.Commands {
	const defaultDNSPort = 53

	commands := cli.Commands{
		&cli.Command{
			Name:   "list",
			Usage:  "list Synthetic Monitoring checks",
			Action: cc.checkList,
			Flags: []cli.Flag{
				&cli.BoolFlag{
					Name:     "include-alerts",
					Usage:    "include alerts in the output (cannot be combined with the filter and paging flags)",
					Required: false,
					Value:    false,
				},
				&cli.StringFlag{
					Name:  "search",
					Usage: "only list checks matching this text",
				},
				&cli.BoolFlag{
					Name:  "enabled",
					Usage: "only list enabled checks, or with --enabled=false only disabled ones",
				},
				&cli.DurationFlag{
					Name:  "min-frequency",
					Usage: "only list checks with a frequency of at least this, for example 10s",
				},
				&cli.DurationFlag{
					Name:  "max-frequency",
					Usage: "only list checks with a frequency of at most this, for example 5m",
				},
				&cli.GenericFlag{
					Name:  "label",
					Usage: "only list checks with this label, as name=value; can be repeated (at most 10)",
					Value: &labelFilters{},
				},
				&cli.IntFlag{
					Name:  "page-size",
					Usage: "number of checks to request per page; all pages are listed",
				},
			},
		},
		&cli.Command{
			Name:   "get",
			Usage:  "get a Synthetic Monitoring check",
			Action: cc.checkGet,
			Flags: []cli.Flag{
				&cli.Int64Flag{
					Name:     "id",
					Usage:    "id of the check to get",
					Required: true,
				},
			},
		},
		&cli.Command{
			Name: "add",
			Subcommands: []*cli.Command{
				{
					Name:   "ping",
					Usage:  "add a Synthetic Monitoring ping check",
					Action: cc.checkAddPing,
					Flags: []cli.Flag{
						&cli.GenericFlag{
							Name:  "ip-version",
							Usage: "IP version to use to connect to the target",
							Value: newIpVersion(sm.IpVersion_Any),
						},
						&cli.BoolFlag{
							Name:   "dont-fragment",
							Usage:  "set the DF flag for the ICMP packet (deprecated)",
							Hidden: true,
						},
						&cli.Int64Flag{
							Name:  "packet-count",
							Usage: fmt.Sprintf("number of packets to send (1 to %d)", sm.MaxPingPackets),
							Value: 1,
						},
					},
				},
				{
					Name:   "http",
					Usage:  "add a Synthetic Monitoring http check",
					Action: cc.checkAddHttp,
					Flags: []cli.Flag{
						&cli.GenericFlag{
							Name:  "ip-version",
							Usage: "IP version to use to connect to the target",
							Value: newIpVersion(sm.IpVersion_Any),
						},
						&cli.GenericFlag{
							Name:  "method",
							Usage: "method of the request",
							Value: newHttpMethod(sm.HttpMethod_GET),
						},
						&cli.StringSliceFlag{
							Name:  "headers",
							Usage: "headers of the request",
						},
						&cli.StringFlag{
							Name:  "body",
							Usage: "body of the request",
						},
						&cli.BoolFlag{
							Name:  "no-follow-redirects",
							Usage: "do not follow redirects",
						},
						&cli.StringFlag{
							Name:  "bearer-token",
							Usage: "bearer token of the request",
						},
						&cli.BoolFlag{
							Name:  "fail-if-ssl",
							Usage: "fail if any requests goes over SSL",
						},
						&cli.BoolFlag{
							Name:  "fail-if-not-ssl",
							Usage: "fail if any requests does not go over SSL",
						},
						&cli.IntSliceFlag{
							Name:  "valid-status-codes",
							Usage: "valid HTTP status codes",
						},
						&cli.StringSliceFlag{
							Name:  "valid-http-versions",
							Usage: "valid HTTP versions",
						},
						&cli.StringSliceFlag{
							Name:  "fail-if-body-matches-regexp",
							Usage: "fail if the body matches any of the provided regular expressions",
						},
						&cli.StringSliceFlag{
							Name:  "fail-if-body-not-matches-regexp",
							Usage: "fail if the body does not match any of the provided regular expressions",
						},
						&cli.StringSliceFlag{
							Name:  "fail-if-header-matches-regexp",
							Usage: "fail if the headers match any of the provided regular expressions",
						},
						&cli.StringSliceFlag{
							Name:  "fail-if-header-not-matches-regexp",
							Usage: "fail if the headers do not match any of the provided regular expressions",
						},
						&cli.GenericFlag{
							Name:  "compression-algorithm",
							Usage: "decode responses using the specified compression algorithm",
							Value: newCompressionAlgo(sm.CompressionAlgorithm_none),
						},
						&cli.StringFlag{
							Name:  "cache-busting-parameter-name",
							Usage: "name of the query parameter to add to the request to bust the cache",
						},
						&cli.BoolFlag{
							Name:   "secret-manager-enabled",
							Usage:  "deprecated and ignored, the API sets this value by itself",
							Hidden: true,
						},
					},
				},
				{
					Name:   "dns",
					Usage:  "add a Synthetic Monitoring dns check",
					Action: cc.checkAddDns,
					Flags: []cli.Flag{
						&cli.GenericFlag{
							Name:  "ip-version",
							Usage: "IP version to use to connect to the target",
							Value: newIpVersion(sm.IpVersion_Any),
						},
						&cli.StringFlag{
							Name:  "server",
							Usage: "server to query",
						},
						&cli.IntFlag{
							Name:  "port",
							Usage: "port to query",
							Value: defaultDNSPort,
						},
						&cli.GenericFlag{
							Name:  "record-type",
							Usage: "record type to query",
							Value: newDnsRecordType(sm.DnsRecordType_A),
						},
						&cli.GenericFlag{
							Name:  "protocol",
							Usage: "protocol to use to query the server",
							Value: newDnsProtocol(sm.DnsProtocol_UDP),
						},
						&cli.StringSliceFlag{
							Name:  "valid-rcodes",
							Usage: "valid response codes",
						},
						// ValidateAnswer       *DNSRRValidator
						// ValidateAuthority    *DNSRRValidator
						// ValidateAdditional   *DNSRRValidator
					},
				},
				{
					Name:   "tcp",
					Usage:  "add a Synthetic Monitoring tcp check",
					Action: cc.checkAddTcp,
					Flags: []cli.Flag{
						&cli.GenericFlag{
							Name:  "ip-version",
							Usage: "IP version to use to connect to the target",
							Value: newIpVersion(sm.IpVersion_Any),
						},
						// Tls                  bool               `protobuf:"varint,3,opt,name=tls,proto3" json:"tls,omitempty"`
						&cli.BoolFlag{
							Name:  "tls",
							Usage: "use TLS to connect to the target",
						},
						// TlsConfig            *TLSConfig         `protobuf:"bytes,4,opt,name=tlsConfig,proto3" json:"tlsConfig,omitempty"`
						// InsecureSkipVerify   bool     `protobuf:"varint,1,opt,name=insecureSkipVerify,proto3" json:"insecureSkipVerify,omitempty"`
						&cli.BoolFlag{
							Name:  "tls-insecure-skip-verify",
							Usage: "skip verification of the server certificate",
						},
						// CACert               []byte   `protobuf:"bytes,2,opt,name=CACert,proto3" json:"caCert,omitempty"`
						&cli.StringFlag{
							Name:  "tls-ca-cert",
							Usage: "CA certificate to use to verify the server certificate",
						},
						// ClientCert           []byte   `protobuf:"bytes,3,opt,name=clientCert,proto3" json:"clientCert,omitempty"`
						&cli.StringFlag{
							Name:  "tls-client-cert",
							Usage: "client certificate to use to connect to the target",
						},
						// ClientKey            []byte   `protobuf:"bytes,4,opt,name=clientKey,proto3" json:"clientKey,omitempty"`
						&cli.StringFlag{
							Name:  "tls-client-key",
							Usage: "client key to use to connect to the target",
						},
						// ServerName           string   `protobuf:"bytes,5,opt,name=serverName,proto3" json:"serverName,omitempty"`
						&cli.StringFlag{
							Name:  "tls-server-name",
							Usage: "server name to use to connect to the target",
						},
						// QueryResponse        []TCPQueryResponse `protobuf:"bytes,5,rep,name=queryResponse,proto3" json:"queryResponse,omitempty"`
					},
				},
			},
		},
		&cli.Command{
			Name:   "delete",
			Usage:  "delete one or more Synthetic Monitoring checks",
			Action: cc.checkDelete,
			Flags: []cli.Flag{
				&cli.Int64SliceFlag{
					Name:     "id",
					Usage:    "id of the check to delete",
					Required: true,
				},
			},
		},
	}

	for _, cmd := range commands {
		if cmd.Name != "add" {
			continue
		}
		for _, subCmd := range cmd.Subcommands {
			commonCheckFlags := getCommonCheckFlags()
			flags := make([]cli.Flag, 0, len(commonCheckFlags)+len(subCmd.Flags))
			flags = append(flags, commonCheckFlags...)
			flags = append(flags, subCmd.Flags...)
			subCmd.Flags = flags
		}
	}

	return commands
}

type ChecksClient ServiceClient

// labelFilters collects the values of a repeatable flag without splitting them
// on commas, which cli.StringSliceFlag would do. Label values may contain
// commas.
type labelFilters []string

func (l *labelFilters) Set(value string) error {
	*l = append(*l, value)

	return nil
}

func (l *labelFilters) String() string {
	if l == nil {
		return ""
	}

	return strings.Join(*l, ", ")
}

// checkListFlags are the flags of "check list" that select the paginated,
// filtered API call. When none of them is set the legacy call is used, so the
// request and the output are the same as before they existed.
var checkListFlags = []string{"search", "enabled", "min-frequency", "max-frequency", "label", "page-size"}

// checkListOptions translates the flags of "check list" into list options. The
// returned bool reports whether any of the flags was set.
func checkListOptions(ctx *cli.Context) ([]smapi.CheckListOption, bool, error) {
	var (
		opts  []smapi.CheckListOption
		isSet bool
	)

	for _, name := range checkListFlags {
		if ctx.IsSet(name) {
			isSet = true

			break
		}
	}

	if !isSet {
		return nil, false, nil
	}

	if ctx.IsSet("page-size") {
		opts = append(opts, smapi.WithPageSize(ctx.Int("page-size")))
	}

	if ctx.IsSet("search") {
		opts = append(opts, smapi.WithSearch(ctx.String("search")))
	}

	if ctx.IsSet("enabled") {
		opts = append(opts, smapi.WithEnabled(ctx.Bool("enabled")))
	}

	if ctx.IsSet("min-frequency") {
		opts = append(opts, smapi.WithMinFrequency(ctx.Duration("min-frequency")))
	}

	if ctx.IsSet("max-frequency") {
		opts = append(opts, smapi.WithMaxFrequency(ctx.Duration("max-frequency")))
	}

	var labels labelFilters
	if v, ok := ctx.Generic("label").(*labelFilters); ok && v != nil {
		labels = *v
	}

	for _, l := range labels {
		name, value, ok := strings.Cut(l, "=")
		if !ok {
			return nil, false, fmt.Errorf("%w: label %q must be name=value", smapi.ErrInvalidListOptions, l)
		}

		opts = append(opts, smapi.WithLabel(name, value))
	}

	// Reject bad input before the caller builds the client, which can
	// authenticate and so has side effects.
	if err := smapi.ValidateCheckListOptions(opts...); err != nil {
		return nil, false, err
	}

	return opts, true, nil
}

func (c ChecksClient) checkList(ctx *cli.Context) error {
	opts, paginated, err := checkListOptions(ctx)
	if err != nil {
		return err
	}

	includeAlerts := ctx.Bool("include-alerts")

	if includeAlerts && paginated {
		return fmt.Errorf("--include-alerts cannot be combined with --%s", strings.Join(checkListFlags, ", --"))
	}

	smClient, cleanup, err := c.ClientBuilder(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = cleanup(ctx.Context) }()

	if includeAlerts {
		return c.listAndPrintChecksWithAlerts(ctx, smClient)
	}

	if paginated {
		return c.listAndPrintCheckPages(ctx, smClient, opts)
	}

	return c.listAndPrintChecks(ctx, smClient)
}

func (c ChecksClient) listAndPrintCheckPages(ctx *cli.Context, smClient *smapi.Client, opts []smapi.CheckListOption) error {
	// Collect every page first so a failure part way through does not leave
	// half a table or half a JSON array on the output.
	// Not nil, so that no results are printed as [] and not null.
	checks := []model.Check{}

	for check, err := range smClient.ChecksIter(ctx.Context, opts...) {
		if err != nil {
			return fmt.Errorf("listing checks: %w", err)
		}

		checks = append(checks, check)
	}

	return c.printChecks(ctx, checks)
}

func (c ChecksClient) listAndPrintChecks(ctx *cli.Context, smClient *smapi.Client) error {
	checks, err := smClient.ListChecks(ctx.Context)
	if err != nil {
		return fmt.Errorf("listing checks: %w", err)
	}

	return c.printChecks(ctx, checks)
}

func (c ChecksClient) printChecks(ctx *cli.Context, checks []model.Check) error {
	jsonWriter := c.JsonWriterBuilder(ctx)

	if done, err := jsonWriter(checks, "marshaling checks"); err != nil || done {
		return err
	}

	w := c.TabWriterBuilder(ctx)
	fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", "id", "type", "job", "target", "enabled", "frequency", "timeout")
	for _, check := range checks {
		fmt.Fprintf(
			w,
			"%d\t%s\t%s\t%s\t%t\t%s\t%s\n",
			check.Id,
			check.Type(),
			check.Job,
			check.Target,
			check.Enabled,
			time.Duration(check.Frequency)*time.Millisecond,
			time.Duration(check.Timeout)*time.Millisecond,
		)
	}
	if err := w.Flush(); err != nil {
		return fmt.Errorf("flushing output: %w", err)
	}

	return nil
}

func (c ChecksClient) listAndPrintChecksWithAlerts(ctx *cli.Context, smClient *smapi.Client) error {
	checks, err := smClient.ListChecksWithAlerts(ctx.Context)
	if err != nil {
		return fmt.Errorf("listing checks: %w", err)
	}

	jsonWriter := c.JsonWriterBuilder(ctx)

	if done, err := jsonWriter(checks, "marshaling checks"); err != nil || done {
		return err
	}

	w := c.TabWriterBuilder(ctx)
	fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", "id", "type", "job", "target", "enabled", "frequency", "timeout")
	for _, check := range checks {
		fmt.Fprintf(
			w,
			"%d\t%s\t%s\t%s\t%t\t%s\t%s\n",
			check.Id,
			check.Type(),
			check.Job,
			check.Target,
			check.Enabled,
			time.Duration(check.Frequency)*time.Millisecond,
			time.Duration(check.Timeout)*time.Millisecond,
		)
		for i, alert := range check.Alerts {
			if i == 0 {
				fmt.Fprintf(w, "\t%s\t%s\t%s\t%s\t%s\t%s\n", "alert name", "alert threshold", "alert period", "alert runbook", "alert status", "alert error")
			}
			fmt.Fprintf(w, "\t%s\t%.2f\t%s\t%s\t%s\t%s\n", alert.Name, alert.Threshold, alert.Period, alert.RunbookUrl, alert.Status, alert.Error)
		}
	}
	if err := w.Flush(); err != nil {
		return fmt.Errorf("flushing output: %w", err)
	}

	return nil
}

func (c ChecksClient) checkGet(ctx *cli.Context) error {
	smClient, cleanup, err := c.ClientBuilder(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = cleanup(ctx.Context) }()

	check, err := smClient.GetCheck(ctx.Context, ctx.Int64("id"))
	if err != nil {
		return fmt.Errorf("getting check: %w", err)
	}

	jsonWriter := c.JsonWriterBuilder(ctx)

	if done, err := jsonWriter(check, "marshaling check"); err != nil || done {
		return err
	}

	return c.showCheck(ctx, os.Stdout, check)
}

func (c ChecksClient) checkAddPing(ctx *cli.Context) error {
	smClient, cleanup, err := c.ClientBuilder(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = cleanup(ctx.Context) }()

	ipVersion := sm.IpVersion(*ctx.Generic("ip-version").(*ipVersion))

	probes, err := smClient.ListProbes(ctx.Context)
	if err != nil {
		return fmt.Errorf("getting probes: %w", err)
	}

	check := sm.Check{
		Job:       ctx.String("job"),
		Target:    ctx.String("target"),
		Frequency: ctx.Duration("frequency").Milliseconds(),
		Timeout:   ctx.Duration("timeout").Milliseconds(),
		Enabled:   ctx.Bool("enabled"),
		Settings: sm.CheckSettings{
			Ping: &sm.PingSettings{
				IpVersion:    ipVersion,
				DontFragment: ctx.Bool("dont-fragment"),
				PacketCount:  ctx.Int64("packet-count"),
			},
		},
	}

	wantedProbes := make(map[string]struct{})

	for _, probe := range ctx.StringSlice("probes") {
		wantedProbes[strings.ToLower(strings.TrimSpace(probe))] = struct{}{}
	}

	if _, found := wantedProbes["all"]; found {
		for _, probe := range probes {
			check.Probes = append(check.Probes, probe.Id)
		}
	} else {
		for _, probe := range probes {
			if _, found := wantedProbes[strings.ToLower(probe.Name)]; found {
				check.Probes = append(check.Probes, probe.Id)
			} else if _, found := wantedProbes[idToStr(probe.Id)]; found {
				check.Probes = append(check.Probes, probe.Id)
			}
		}
	}

	if err := check.Validate(); err != nil {
		return fmt.Errorf("invalid check: %w", err)
	}

	newCheck, err := smClient.AddCheck(ctx.Context, model.Check{Check: check, FolderUid: ctx.String("folder-uid")})
	if err != nil {
		return fmt.Errorf("adding check: %w", err)
	}

	jsonWriter := c.JsonWriterBuilder(ctx)

	if done, err := jsonWriter(newCheck, "marshaling check"); err != nil || done {
		return err
	}

	return c.showCheck(ctx, os.Stdout, newCheck)
}

func (c ChecksClient) checkAddHttp(ctx *cli.Context) error {
	smClient, cleanup, err := c.ClientBuilder(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = cleanup(ctx.Context) }()

	ipVersion := sm.IpVersion(*ctx.Generic("ip-version").(*ipVersion))
	httpMethod := sm.HttpMethod(*ctx.Generic("method").(*httpMethod))
	compressionAlgo := sm.CompressionAlgorithm(*ctx.Generic("compression-algorithm").(*compressionAlgo))

	var validHttpStatusCodes []int32
	if ctx.IsSet("http-status-codes") {
		in := ctx.IntSlice("http-status-codes")
		validHttpStatusCodes = make([]int32, 0, len(in))
		for _, statusCode := range in {
			validHttpStatusCodes = append(validHttpStatusCodes, int32(statusCode))
		}
	}

	probes, err := smClient.ListProbes(ctx.Context)
	if err != nil {
		return fmt.Errorf("getting probes: %w", err)
	}

	check := sm.Check{
		Job:       ctx.String("job"),
		Target:    ctx.String("target"),
		Frequency: ctx.Duration("frequency").Milliseconds(),
		Timeout:   ctx.Duration("timeout").Milliseconds(),
		Enabled:   ctx.Bool("enabled"),
		Settings: sm.CheckSettings{
			Http: &sm.HttpSettings{
				IpVersion:                  ipVersion,
				Method:                     httpMethod,
				Headers:                    ctx.StringSlice("headers"),
				Body:                       ctx.String("body"),
				NoFollowRedirects:          ctx.Bool("no-follow-redirects"),
				BearerToken:                ctx.String("bearer-token"),
				SecretManagerEnabled:       ctx.Bool("secret-manager-enabled"), //nolint:staticcheck // agents before v0.69.0 need it until the API sets it by itself
				FailIfSSL:                  ctx.Bool("fail-if-ssl"),
				FailIfNotSSL:               ctx.Bool("fail-if-not-ssl"),
				ValidStatusCodes:           validHttpStatusCodes,
				ValidHTTPVersions:          ctx.StringSlice("valid-http-versions"),
				FailIfBodyMatchesRegexp:    ctx.StringSlice("fail-if-body-matches-regexp"),
				FailIfBodyNotMatchesRegexp: ctx.StringSlice("fail-if-body-not-matches-regexp"),
				// FailIfHeaderMatchesRegexp:    c.StringSlice("fail-if-header-matches-regexp"),
				// FailIfHeaderNotMatchesRegexp: c.StringSlice("fail-if-header-not-matches-regexp"),
				Compression:                compressionAlgo,
				CacheBustingQueryParamName: ctx.String("cache-busting-query-param-name"),
			},
		},
	}

	wantedProbes := make(map[string]struct{})

	for _, probe := range ctx.StringSlice("probes") {
		wantedProbes[strings.ToLower(strings.TrimSpace(probe))] = struct{}{}
	}

	if _, found := wantedProbes["all"]; found {
		for _, probe := range probes {
			check.Probes = append(check.Probes, probe.Id)
		}
	} else {
		for _, probe := range probes {
			if _, found := wantedProbes[strings.ToLower(probe.Name)]; found {
				check.Probes = append(check.Probes, probe.Id)
			} else if _, found := wantedProbes[idToStr(probe.Id)]; found {
				check.Probes = append(check.Probes, probe.Id)
			}
		}
	}

	if err := check.Validate(); err != nil {
		return fmt.Errorf("invalid check: %w", err)
	}

	newCheck, err := smClient.AddCheck(ctx.Context, model.Check{Check: check, FolderUid: ctx.String("folder-uid")})
	if err != nil {
		return fmt.Errorf("adding check: %w", err)
	}

	jsonWriter := c.JsonWriterBuilder(ctx)

	if done, err := jsonWriter(newCheck, "marshaling check"); err != nil || done {
		return err
	}

	return c.showCheck(ctx, os.Stdout, newCheck)
}

func (c ChecksClient) checkAddDns(ctx *cli.Context) error {
	smClient, cleanup, err := c.ClientBuilder(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = cleanup(ctx.Context) }()

	ipVersion := sm.IpVersion(*ctx.Generic("ip-version").(*ipVersion))

	check := sm.Check{
		Job:       ctx.String("job"),
		Target:    ctx.String("target"),
		Frequency: ctx.Duration("frequency").Milliseconds(),
		Timeout:   ctx.Duration("timeout").Milliseconds(),
		Enabled:   ctx.Bool("enabled"),
		Settings: sm.CheckSettings{
			Dns: &sm.DnsSettings{
				IpVersion:   ipVersion,
				Server:      ctx.String("server"),
				Port:        int32(ctx.Int("port")),
				RecordType:  sm.DnsRecordType(*ctx.Generic("record-type").(*dnsRecordType)),
				Protocol:    sm.DnsProtocol(*ctx.Generic("protocol").(*dnsProtocol)),
				ValidRCodes: ctx.StringSlice("valid-rcodes"),
				// ValidateAnswer       *DNSRRValidator
				// ValidateAuthority    *DNSRRValidator
				// ValidateAdditional   *DNSRRValidator
			},
		},
	}

	probes, err := smClient.ListProbes(ctx.Context)
	if err != nil {
		return fmt.Errorf("getting probes: %w", err)
	}

	wantedProbes := make(map[string]struct{})

	for _, probe := range ctx.StringSlice("probes") {
		wantedProbes[strings.ToLower(strings.TrimSpace(probe))] = struct{}{}
	}

	if _, found := wantedProbes["all"]; found {
		for _, probe := range probes {
			check.Probes = append(check.Probes, probe.Id)
		}
	} else {
		for _, probe := range probes {
			if _, found := wantedProbes[strings.ToLower(probe.Name)]; found {
				check.Probes = append(check.Probes, probe.Id)
			} else if _, found := wantedProbes[idToStr(probe.Id)]; found {
				check.Probes = append(check.Probes, probe.Id)
			}
		}
	}

	if err := check.Validate(); err != nil {
		return fmt.Errorf("invalid check: %w", err)
	}

	newCheck, err := smClient.AddCheck(ctx.Context, model.Check{Check: check, FolderUid: ctx.String("folder-uid")})
	if err != nil {
		return fmt.Errorf("adding check: %w", err)
	}

	jsonWriter := c.JsonWriterBuilder(ctx)

	if done, err := jsonWriter(newCheck, "marshaling check"); err != nil || done {
		return err
	}

	return c.showCheck(ctx, os.Stdout, newCheck)
}

func (c ChecksClient) checkAddTcp(ctx *cli.Context) error {
	smClient, cleanup, err := c.ClientBuilder(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = cleanup(ctx.Context) }()

	ipVersion := sm.IpVersion(*ctx.Generic("ip-version").(*ipVersion))

	check := sm.Check{
		Job:       ctx.String("job"),
		Target:    ctx.String("target"),
		Frequency: ctx.Duration("frequency").Milliseconds(),
		Timeout:   ctx.Duration("timeout").Milliseconds(),
		Enabled:   ctx.Bool("enabled"),
		Settings: sm.CheckSettings{
			Tcp: &sm.TcpSettings{
				IpVersion: ipVersion,
				Tls:       ctx.Bool("tls"),
				TlsConfig: &sm.TLSConfig{
					InsecureSkipVerify: ctx.Bool("tls-insecure-skip-verify"),
					CACert:             []byte(ctx.String("tls-ca-cert")),
					ClientCert:         []byte(ctx.String("tls-client-cert")),
					ClientKey:          []byte(ctx.String("tls-client-key")),
					ServerName:         ctx.String("tls-server-name"),
				},
				// QueryResponse        []TCPQueryResponse `protobuf:"bytes,5,rep,name=queryResponse,proto3" json:"queryResponse,omitempty"`
			},
		},
	}

	probes, err := smClient.ListProbes(ctx.Context)
	if err != nil {
		return fmt.Errorf("getting probes: %w", err)
	}

	wantedProbes := make(map[string]struct{})

	for _, probe := range ctx.StringSlice("probes") {
		wantedProbes[strings.ToLower(strings.TrimSpace(probe))] = struct{}{}
	}

	if _, found := wantedProbes["all"]; found {
		for _, probe := range probes {
			check.Probes = append(check.Probes, probe.Id)
		}
	} else {
		for _, probe := range probes {
			if _, found := wantedProbes[strings.ToLower(probe.Name)]; found {
				check.Probes = append(check.Probes, probe.Id)
			} else if _, found := wantedProbes[idToStr(probe.Id)]; found {
				check.Probes = append(check.Probes, probe.Id)
			}
		}
	}

	if err := check.Validate(); err != nil {
		return fmt.Errorf("invalid check: %w", err)
	}

	newCheck, err := smClient.AddCheck(ctx.Context, model.Check{Check: check, FolderUid: ctx.String("folder-uid")})
	if err != nil {
		return fmt.Errorf("adding check: %w", err)
	}

	jsonWriter := c.JsonWriterBuilder(ctx)

	if done, err := jsonWriter(newCheck, "marshaling check"); err != nil || done {
		return err
	}

	return c.showCheck(ctx, os.Stdout, newCheck)
}

func (c ChecksClient) checkDelete(ctx *cli.Context) error {
	smClient, cleanup, err := c.ClientBuilder(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = cleanup(ctx.Context) }()

	for _, id := range ctx.Int64Slice("id") {
		err := smClient.DeleteCheck(ctx.Context, id)
		if err != nil {
			return fmt.Errorf("deleting check %d: %w", id, err)
		}
	}

	jsonWriter := c.JsonWriterBuilder(ctx)

	if done, err := jsonWriter(struct{}{}, "marshaling result"); err != nil || done {
		return err
	}

	return nil
}

func (c ChecksClient) showCheck(ctx *cli.Context, output io.Writer, check *model.Check) error {
	w := c.TabWriterBuilder(ctx)
	fmt.Fprintf(w, "%s:\t%d\n", "id", check.Id)
	fmt.Fprintf(w, "%s:\t%s\n", "type", check.Type())
	fmt.Fprintf(w, "%s:\t%s\n", "job", check.Job)
	fmt.Fprintf(w, "%s:\t%s\n", "target", check.Target)
	fmt.Fprintf(w, "%s:\t%t\n", "enabled", check.Enabled)
	fmt.Fprintf(w, "%s:\t%s\n", "frequency", time.Duration(check.Frequency)*time.Millisecond)
	fmt.Fprintf(w, "%s:\t%s\n", "timeout", time.Duration(check.Timeout)*time.Millisecond)
	fmt.Fprintf(w, "%s:\t%s\n", "folder-uid", check.FolderUid)
	fmt.Fprintf(w, "%s:\t%s\n", "created", formatSMTime(check.Created))
	fmt.Fprintf(w, "%s:\t%s\n", "modified", formatSMTime(check.Modified))

	if err := w.Flush(); err != nil {
		return fmt.Errorf("flushing output: %w", err)
	}

	return nil
}

func valueToString(value interface{}) string {
	buf, err := json.Marshal(value)
	if err != nil {
		return "<invalid>"
	}

	out, err := strconv.Unquote(string(buf))
	if err != nil {
		return "<invalid>"
	}

	return out
}

type ipVersion sm.IpVersion

func (v *ipVersion) Set(value string) error {
	var tmp sm.IpVersion

	if err := json.Unmarshal([]byte(`"`+value+`"`), &tmp); err != nil {
		return fmt.Errorf("parsing ip version: %w", err)
	}

	*v = ipVersion(tmp)

	return nil
}

func (v *ipVersion) String() string {
	tmp := sm.IpVersion(*v)

	return valueToString(&tmp)
}

func newIpVersion(v sm.IpVersion) *ipVersion {
	tmp := ipVersion(v)

	return &tmp
}

type httpMethod sm.HttpMethod

func (v *httpMethod) Set(value string) error {
	var tmp sm.HttpMethod

	if err := json.Unmarshal([]byte(`"`+value+`"`), &tmp); err != nil {
		return fmt.Errorf("parsing http method: %w", err)
	}

	*v = httpMethod(tmp)

	return nil
}

func (v *httpMethod) String() string {
	tmp := sm.HttpMethod(*v)

	return valueToString(&tmp)
}

func newHttpMethod(v sm.HttpMethod) *httpMethod {
	tmp := httpMethod(v)

	return &tmp
}

type compressionAlgo sm.CompressionAlgorithm

func (v *compressionAlgo) Set(value string) error {
	var tmp sm.CompressionAlgorithm

	if err := json.Unmarshal([]byte(`"`+value+`"`), &tmp); err != nil {
		return fmt.Errorf("parsing compression algorithm: %w", err)
	}

	*v = compressionAlgo(tmp)

	return nil
}

func (v *compressionAlgo) String() string {
	tmp := sm.CompressionAlgorithm(*v)

	return valueToString(&tmp)
}

func newCompressionAlgo(v sm.CompressionAlgorithm) *compressionAlgo {
	tmp := compressionAlgo(v)

	return &tmp
}

type dnsRecordType sm.DnsRecordType

func (v *dnsRecordType) Set(value string) error {
	var tmp sm.DnsRecordType

	if err := json.Unmarshal([]byte(`"`+value+`"`), &tmp); err != nil {
		return fmt.Errorf("parsing dns record type: %w", err)
	}

	*v = dnsRecordType(tmp)

	return nil
}

func (v *dnsRecordType) String() string {
	tmp := sm.DnsRecordType(*v)

	return valueToString(&tmp)
}

func newDnsRecordType(v sm.DnsRecordType) *dnsRecordType {
	tmp := dnsRecordType(v)

	return &tmp
}

type dnsProtocol sm.DnsProtocol

func (v *dnsProtocol) Set(value string) error {
	var tmp sm.DnsProtocol

	if err := json.Unmarshal([]byte(`"`+value+`"`), &tmp); err != nil {
		return fmt.Errorf("parsing dns protocol: %w", err)
	}

	*v = dnsProtocol(tmp)

	return nil
}

func (v *dnsProtocol) String() string {
	tmp := sm.DnsProtocol(*v)

	return valueToString(&tmp)
}

func newDnsProtocol(v sm.DnsProtocol) *dnsProtocol {
	tmp := dnsProtocol(v)

	return &tmp
}

func idToStr(id int64) string {
	const base = 10

	return strconv.FormatInt(id, base)
}
