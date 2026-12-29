package aws

import (
	"context"
	"crypto/sha1" //nolint:gosec // the name AWS's tools give a file, no protection
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jymchng/onlybash/internal/calls"
	"github.com/jymchng/onlybash/internal/cloud"
	"github.com/jymchng/onlybash/internal/disk"
	"github.com/jymchng/onlybash/internal/envvar"
	"github.com/jymchng/onlybash/internal/errs"
	"github.com/jymchng/onlybash/internal/netenv"
)

// resolver is one search for credentials.
type resolver struct {
	files files
	seen  []string // profiles, against a circle
}

// Endpoint is the address of an AWS service: what the variable
// AWS_ENDPOINT_URL_<SERVICE> or AWS_ENDPOINT_URL says, else std.
func Endpoint(service, std string) string {
	for _, name := range []string{"AWS_ENDPOINT_URL_" + service, "AWS_ENDPOINT_URL"} {
		if v := envvar.Get(name); strings.HasPrefix(v, "https://") || strings.HasPrefix(v, "http://") {
			return strings.TrimRight(v, "/")
		}
	}
	return std
}

func noRedirect(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

var (
	// web is for AWS's public addresses, by way of the proxy if there is one.
	web = &http.Client{Transport: netenv.Default(), CheckRedirect: noRedirect}
	// near is for the metadata services of the machine itself.
	near = &http.Client{CheckRedirect: noRedirect, Timeout: 5 * time.Second, Transport: &http.Transport{
		DialContext: (&net.Dialer{Timeout: time.Second}).DialContext, DisableKeepAlives: true,
	}}
)

const maxAnswer = 1 << 20

func answer(client *http.Client, r *http.Request) (int, []byte, error) {
	resp, err := client.Do(r)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	return resp.StatusCode, b, err
}

func noAnswer(what string, err error) error {
	if e, ok := err.(*url.Error); ok { //nolint:errorlint // net/http returns it as it is
		err = e.Err // without the address, whose query names the account
	}
	return &cloud.CredentialError{What: "No answer from " + what + " (" + err.Error() + ")", Do: "Check the network, and HTTPS_PROXY if you need a proxy, then send it again."}
}

func (r resolver) profileInUse(ctx context.Context) (Credentials, error) {
	name := Profile()
	if r.files.profiles[name] == nil {
		if !envvar.Set("AWS_PROFILE") {
			return Credentials{}, errNone
		}
		return Credentials{}, &cloud.CredentialError{What: "There is no AWS profile " + strconv.Quote(name) + " (AWS_PROFILE)",
			Do: "Correct AWS_PROFILE, then run: onlybash restart · or make the profile: aws configure --profile " + shellWord(name)}
	}
	return r.profile(ctx, name)
}

func (r resolver) profile(ctx context.Context, name string) (Credentials, error) {
	p := r.files.profiles[name]
	again := slices.Contains(r.seen, name)
	static := p["aws_access_key_id"] != "" && p["aws_secret_access_key"] != ""
	if again && !static {
		return Credentials{}, &cloud.CredentialError{What: "The AWS profile " + strconv.Quote(name) + " leads back to itself", Do: "Correct its source_profile in ~/.aws/config."}
	}
	r.seen = append(slices.Clip(r.seen), name)
	switch {
	case p["role_arn"] != "" && !again && p["web_identity_token_file"] != "":
		return withWebIdentity(ctx, p["role_arn"], p["web_identity_token_file"], p["role_session_name"], r.regionOf(p), "profile "+name)
	case p["role_arn"] != "" && !again && (p["source_profile"] != "" || p["credential_source"] != ""):
		return r.assumeRole(ctx, name, p)
	case static:
		return Credentials{AccessKeyID: p["aws_access_key_id"], SecretAccessKey: p["aws_secret_access_key"], SessionToken: p["aws_session_token"], Source: "profile " + name}, nil
	case p["sso_account_id"] != "" && p["sso_role_name"] != "":
		return r.sso(ctx, name, p)
	case p["credential_process"] != "":
		c, err := fromCommand(ctx, p["credential_process"], "credential_process in profile "+name)
		return c, err
	case p["login_session"] != "":
		return throughCLI(ctx, name, "aws login")
	}
	if len(r.seen) == 1 && !envvar.Set("AWS_PROFILE") {
		return Credentials{}, errNone // [default] with a region alone
	}
	return Credentials{}, &cloud.CredentialError{What: "The AWS profile " + strconv.Quote(name) + " has no credentials",
		Do: "Add them: aws configure --profile " + shellWord(name) + " · or aws configure sso --profile " + shellWord(name)}
}

func (r resolver) regionOf(p map[string]string) string {
	if ValidRegion(p["region"]) {
		return p["region"]
	}
	region, _ := Region()
	return region
}

func (r resolver) assumeRole(ctx context.Context, name string, p map[string]string) (Credentials, error) {
	if p["mfa_serial"] != "" {
		return Credentials{}, &cloud.CredentialError{What: "The AWS profile " + strconv.Quote(name) + " asks for an MFA code, which OnlyBash cannot ask you for",
			Do: "Let AWS's tool ask in a terminal and take its result: eval \"$(aws configure export-credentials --profile " + shellWord(name) + " --format env)\" && onlybash restart"}
	}
	var from Credentials
	var err error
	if src := p["source_profile"]; src != "" {
		if r.files.profiles[src] == nil {
			return Credentials{}, &cloud.CredentialError{What: "The AWS profile " + strconv.Quote(name) + " names a source_profile that does not exist", Do: "Correct it in ~/.aws/config."}
		}
		from, err = r.profile(ctx, src)
	} else {
		switch p["credential_source"] {
		case "Environment":
			from, err = r.environment(ctx)
		case "EcsContainer":
			from, err = r.container(ctx)
		case "Ec2InstanceMetadata":
			from, err = r.machine(ctx)
		default:
			err = errNone
		}
		if err == errNone { //nolint:errorlint // never wrapped
			err = &cloud.CredentialError{What: "The AWS profile " + strconv.Quote(name) + " finds nothing at its credential_source", Do: "Correct it in ~/.aws/config: Environment, EcsContainer or Ec2InstanceMetadata."}
		}
	}
	if err != nil {
		return Credentials{}, err
	}
	form := url.Values{"Action": {"AssumeRole"}, "RoleArn": {p["role_arn"]}, "RoleSessionName": {sessionName(p["role_session_name"])}}
	if v := p["external_id"]; v != "" {
		form.Set("ExternalId", v)
	}
	if n, err := strconv.Atoi(p["duration_seconds"]); err == nil && n > 0 {
		form.Set("DurationSeconds", strconv.Itoa(n))
	}
	return sts(ctx, form, r.regionOf(p), &from, "profile "+name)
}

func sessionName(s string) string {
	if s == "" {
		return "onlybash"
	}
	return s
}

func (r resolver) webIdentity(ctx context.Context) (Credentials, error) {
	file, role := envvar.Get("AWS_WEB_IDENTITY_TOKEN_FILE"), envvar.Get("AWS_ROLE_ARN")
	if file == "" || role == "" {
		return Credentials{}, errNone
	}
	region, _ := Region()
	return withWebIdentity(ctx, role, file, envvar.Get("AWS_ROLE_SESSION_NAME"), region, "AWS_WEB_IDENTITY_TOKEN_FILE")
}

func withWebIdentity(ctx context.Context, role, file, session, region, source string) (Credentials, error) {
	token, err := disk.ReadRegular(file, maxShared)
	if err != nil {
		return Credentials{}, &cloud.CredentialError{What: "The web identity token of " + source + " cannot be read", Do: "Check the file it names."}
	}
	return sts(ctx, url.Values{"Action": {"AssumeRoleWithWebIdentity"}, "RoleArn": {role}, "RoleSessionName": {sessionName(session)},
		"WebIdentityToken": {strings.TrimSpace(string(token))}}, region, nil, source)
}

// sts asks the Security Token Service for the credentials of a role.
func sts(ctx context.Context, form url.Values, region string, signer *Credentials, source string) (Credentials, error) {
	form.Set("Version", "2011-06-15")
	body := []byte(form.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, Endpoint("STS", "https://sts."+region+"."+Domain(region))+"/", strings.NewReader(string(body)))
	if err != nil {
		return Credentials{}, err
	}
	calls.SetHeader(req.Header, "Content-Type", "application/x-www-form-urlencoded; charset=utf-8")
	if signer != nil {
		Sign(req, body, *signer, region, "sts", time.Now())
	}
	status, raw, err := answer(web, req)
	if err != nil {
		return Credentials{}, noAnswer("AWS's token service (STS)", err)
	}
	var out struct {
		Role struct{ Credentials stsCredentials } `xml:"AssumeRoleResult"`
		Web  struct{ Credentials stsCredentials } `xml:"AssumeRoleWithWebIdentityResult"`
		Code string                               `xml:"Error>Code"`
	}
	err = xml.Unmarshal(raw, &out)
	got := out.Role.Credentials
	if got.AccessKeyId == "" {
		got = out.Web.Credentials
	}
	if status != http.StatusOK || err != nil || got.AccessKeyId == "" {
		return Credentials{}, stsRefused(status, out.Code, source, signer)
	}
	return Credentials{AccessKeyID: got.AccessKeyId, SecretAccessKey: got.SecretAccessKey, SessionToken: got.SessionToken, Expires: got.Expiration, Source: source}, nil
}

type stsCredentials struct {
	AccessKeyId, SecretAccessKey, SessionToken string
	Expiration                                 time.Time
}

func stsRefused(status int, code, source string, signer *Credentials) error {
	if code == "" {
		code = "HTTP " + strconv.Itoa(status)
	}
	e := &cloud.CredentialError{What: "AWS gives no credentials for the role of " + source + " (" + code + ")"}
	switch {
	case Expired(code):
		e.SignIn = true
		e.Do = SignInAgain("")
		if signer != nil {
			e.Do = SignInAgain(strings.TrimPrefix(signer.Source, "profile "))
		}
	case Clock(code):
		e.Do = "Its clock and the one of this computer differ. Set this computer's clock, then send it again."
	case code == "AccessDenied":
		e.Do = "Check the role_arn, and that the role's trust policy lets you assume it."
	default:
		e.Do = "Check the profile with: aws sts get-caller-identity"
	}
	return e
}

// Expired reports whether AWS's error code means that the credentials are no
// longer, or never were, known.
func Expired(code string) bool {
	switch code {
	case "ExpiredToken", "ExpiredTokenException", "InvalidClientTokenId", "UnrecognizedClientException", "UnauthorizedException":
		return true
	}
	return false
}

// Clock reports whether the code is about the time of the request.
func Clock(code string) bool {
	return code == "RequestTimeTooSkewed" || code == "RequestExpired" || code == "RequestInTheFuture"
}

// sso takes the sign-in that `aws sso login` left on disk to the credentials
// of a role.
func (r resolver) sso(ctx context.Context, name string, p map[string]string) (Credentials, error) {
	key, region := p["sso_start_url"], p["sso_region"]
	if s := p["sso_session"]; s != "" {
		key = s
		if in := r.files.sessions[s]; in["sso_region"] != "" {
			region = in["sso_region"]
		}
	}
	if !ValidRegion(region) {
		return Credentials{}, &cloud.CredentialError{What: "The AWS profile " + strconv.Quote(name) + " names no sso_region", Do: "Set it up again: aws configure sso --profile " + shellWord(name)}
	}
	sum := sha1.Sum([]byte(key)) //nolint:gosec // see the import
	var token struct {
		AccessToken, RefreshToken string
		ExpiresAt                 time.Time
	}
	raw, err := disk.ReadRegular(awsHome(filepath.Join(".aws", "sso", "cache", hex.EncodeToString(sum[:])+".json")), maxShared)
	if err == nil {
		err = json.Unmarshal(raw, &token)
	}
	over := expired("The AWS sign-in of profile "+strconv.Quote(name)+" is over", SignInAgain(name))
	if err != nil || token.AccessToken == "" {
		return Credentials{}, over
	}
	if time.Until(token.ExpiresAt) <= 0 {
		if token.RefreshToken != "" { // AWS's tool renews it, and writes the new one to disk
			if c, err := throughCLI(ctx, name, ""); err == nil {
				return c, nil
			}
		}
		return Credentials{}, over
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, Endpoint("SSO", "https://portal.sso."+region+"."+Domain(region))+
		"/federation/credentials?"+url.Values{"role_name": {p["sso_role_name"]}, "account_id": {p["sso_account_id"]}}.Encode(), nil)
	if err != nil {
		return Credentials{}, err
	}
	calls.SetHeader(req.Header, "X-Amz-Sso_bearer_token", token.AccessToken)
	status, body, err := answer(web, req)
	switch {
	case err != nil:
		return Credentials{}, noAnswer("AWS IAM Identity Center", err)
	case status == http.StatusUnauthorized:
		return Credentials{}, over
	}
	var out struct {
		RoleCredentials struct {
			AccessKeyId, SecretAccessKey, SessionToken string
			Expiration                                 int64
		}
	}
	err = json.Unmarshal(body, &out)
	if got := out.RoleCredentials; status == http.StatusOK && err == nil && got.AccessKeyId != "" {
		return Credentials{AccessKeyID: got.AccessKeyId, SecretAccessKey: got.SecretAccessKey, SessionToken: got.SessionToken, Expires: time.UnixMilli(got.Expiration), Source: "profile " + name}, nil
	}
	return Credentials{}, &cloud.CredentialError{What: "AWS IAM Identity Center gives no credentials for profile " + strconv.Quote(name) + " (HTTP " + strconv.Itoa(status) + ")",
		Do: "Check its sso_account_id and sso_role_name, and that the role is yours."}
}

// throughCLI lets AWS's own tool, which signed the person in, make
// credentials of a sign-in that only it can renew.
func throughCLI(ctx context.Context, profile, signIn string) (Credentials, error) {
	aws, err := exec.LookPath("aws")
	if err != nil {
		return Credentials{}, &cloud.CredentialError{What: "The AWS profile " + strconv.Quote(profile) + " needs AWS's own tool (aws), which is not here", Do: "Install the AWS CLI, version 2.32 or later, or use another profile."}
	}
	cmd := exec.CommandContext(ctx, aws, "configure", "export-credentials", "--profile", profile, "--format", "process")
	if home := awsHome("."); home != "" {
		cmd.Dir = home
	}
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	var p printed
	if err == nil {
		err = json.Unmarshal(out, &p)
	}
	if err != nil || p.AccessKeyId == "" || p.SecretAccessKey == "" {
		do := SignInAgain(profile)
		if signIn != "" {
			do = strings.ReplaceAll(do, "aws sso login", signIn)
		}
		return Credentials{}, expired("The AWS sign-in of profile "+strconv.Quote(profile)+" is over", do)
	}
	c := Credentials{AccessKeyID: p.AccessKeyId, SecretAccessKey: p.SecretAccessKey, SessionToken: p.SessionToken, Source: "profile " + profile}
	c.Expires, _ = time.Parse(time.RFC3339, p.Expiration)
	return c, nil
}

// metadata is what the services on AWS's own machines answer.
type metadata struct {
	AccessKeyId, SecretAccessKey, Token string
	Expiration                          time.Time
}

func (m metadata) credentials(source string) (Credentials, error) {
	if m.AccessKeyId == "" || m.SecretAccessKey == "" {
		return Credentials{}, errNone
	}
	return Credentials{AccessKeyID: m.AccessKeyId, SecretAccessKey: m.SecretAccessKey, SessionToken: m.Token, Expires: m.Expiration, Source: source}, nil
}

// container asks the service that a task at ECS or EKS has beside it.
func (r resolver) container(ctx context.Context) (Credentials, error) {
	rel, full := envvar.Get("AWS_CONTAINER_CREDENTIALS_RELATIVE_URI"), envvar.Get("AWS_CONTAINER_CREDENTIALS_FULL_URI")
	switch {
	case strings.HasPrefix(rel, "/"):
		full = "http://169.254.170.2" + rel
	case full == "":
		return Credentials{}, errNone
	}
	u, err := url.Parse(full)
	if err != nil || u.Scheme != "https" && !(u.Scheme == "http" && containerHost(u.Hostname())) {
		return Credentials{}, &cloud.CredentialError{What: "AWS_CONTAINER_CREDENTIALS_FULL_URI is no address of this machine", Do: "Use https, a loopback address or the container service's own."}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, full, nil)
	if err != nil {
		return Credentials{}, errs.Errorf("AWS_CONTAINER_CREDENTIALS_FULL_URI: %w", err)
	}
	token := envvar.Get("AWS_CONTAINER_AUTHORIZATION_TOKEN")
	if f := envvar.Get("AWS_CONTAINER_AUTHORIZATION_TOKEN_FILE"); f != "" {
		if b, err := os.ReadFile(f); err == nil {
			token = strings.TrimSpace(string(b))
		}
	}
	if token != "" && !strings.ContainsAny(token, "\r\n") {
		calls.SetHeader(req.Header, "Authorization", token)
	}
	status, body, err := answer(near, req)
	if err != nil {
		return Credentials{}, noAnswer("the container's credential service", err)
	}
	var m metadata
	if status != http.StatusOK || json.Unmarshal(body, &m) != nil || m.AccessKeyId == "" {
		return Credentials{}, &cloud.CredentialError{What: "The container's credential service gives no credentials (HTTP " + strconv.Itoa(status) + ")", Do: "Check the task's role."}
	}
	return m.credentials("the container's role")
}

func containerHost(host string) bool {
	return host == "169.254.170.2" || host == "169.254.170.23" || host == "fd00:ec2::23" || netenv.Loopback(host)
}

// machine asks the metadata service of a machine at EC2 (IMDSv2).
func (r resolver) machine(ctx context.Context) (Credentials, error) {
	if envvar.Truthy("AWS_EC2_METADATA_DISABLED") {
		return Credentials{}, errNone
	}
	base := strings.TrimRight(envvar.Get("AWS_EC2_METADATA_SERVICE_ENDPOINT"), "/")
	if base == "" {
		base = "http://169.254.169.254"
	}
	ask := func(method, path, header, value string) (string, bool) {
		req, err := http.NewRequestWithContext(ctx, method, base+path, nil)
		if err != nil {
			return "", false
		}
		calls.SetHeader(req.Header, header, value)
		status, body, err := answer(near, req)
		return strings.TrimSpace(string(body)), err == nil && status == http.StatusOK
	}
	token, ok := ask(http.MethodPut, "/latest/api/token", "X-Aws-Ec2-Metadata-Token-Ttl-Seconds", "300")
	if !ok || token == "" {
		return Credentials{}, errNone
	}
	const at = "/latest/meta-data/iam/security-credentials/"
	role, ok := ask(http.MethodGet, at, "X-Aws-Ec2-Metadata-Token", token)
	role, _, _ = strings.Cut(role, "\n")
	if !ok || role == "" {
		return Credentials{}, errNone
	}
	raw, ok := ask(http.MethodGet, at+Escape(role), "X-Aws-Ec2-Metadata-Token", token)
	var m metadata
	if !ok || json.Unmarshal([]byte(raw), &m) != nil {
		return Credentials{}, errNone
	}
	return m.credentials("this machine's role")
}
