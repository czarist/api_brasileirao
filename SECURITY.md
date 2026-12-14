# Security Policy

## Supported Versions

Security fixes are provided for the latest version of the project on the default branch.

| Version | Supported |
| --- | --- |
| Latest version on the default branch | Yes |
| Older versions and commits | No |

## Reporting a Vulnerability

Please report security vulnerabilities privately.

**Do not open public GitHub issues, discussions, or pull requests containing vulnerability details.**

To report a vulnerability:

1. Open the repository's **Security** tab on GitHub.
2. Select **Report a vulnerability**, if private vulnerability reporting is enabled.
3. Describe the issue, its potential impact, and the affected components.
4. Include reproduction steps or a minimal proof of concept, when available.
5. Suggest a possible mitigation, if known.

If private vulnerability reporting is unavailable, contact the repository maintainer through an established private communication channel.

Do not include credentials, access tokens, personal information, or production database contents in reports.

## Disclosure Policy

Please allow the maintainers an opportunity to investigate and address reported vulnerabilities before public disclosure.

Security reports will be evaluated according to their impact, reproducibility, and affected components.

No specific response or remediation deadline is guaranteed.

## Security Scope

Security reports may concern:

- REST API endpoints, input validation, and rate limiting.
- PostgreSQL queries, database access, and data integrity.
- Authentication or authorization vulnerabilities, where applicable.
- Server-side request forgery (SSRF) and unsafe HTTP redirects.
- Web scraping adapters and external HTTP requests.
- Exposure of environment variables, credentials, or sensitive information.
- Dependency vulnerabilities and container security.
- Denial-of-service vulnerabilities and resource exhaustion.
- Insecure configuration or deployment practices.

## Security Practices

The project follows these security principles:

- API handlers read stored data and do not scrape external websites.
- Scraping adapters access only their configured or explicitly permitted sources.
- External HTTP requests enforce response size limits and request rate limits.
- Source access controls, authentication, and CAPTCHA protections must not be bypassed.
- Database credentials and other secrets must remain outside version control.
- Application errors must not expose internal implementation details to API clients.
- Database migrations are executed separately from the API and worker processes.
- Failed or incomplete data collection must not overwrite the last valid snapshot.
- Dependencies should be reviewed for known vulnerabilities.
- API keys are stored only as SHA-256 hashes and shown to their owner once. Portal session tokens are stored the same way.
- The portal signs in through GitHub OAuth with a one-time `state` cookie. It keeps the GitHub id and login, not the GitHub token or an email address.
- Portal cookies are `HttpOnly` and `SameSite=Lax`, and `Secure` on https. Portal writes are refused unless `Origin` equals `PORTAL_PUBLIC_URL`.
- The portal sends a strict Content Security Policy and forbids framing.
- Deleting a portal account deletes its keys, usage, and sessions at once.

## Security Verification

The repository provides the following verification commands:

- `make test`: Run automated tests.
- `make vet`: Run Go static analysis.
- `make vuln`: Check Go dependencies for known vulnerabilities.
- `make openapi`: Validate the API contract.
- `make check`: Run the project's configured checks.

These checks help identify security issues but do not guarantee that the application is free from vulnerabilities.

## Responsible Testing

Security research must be conducted responsibly.

- Test only systems and environments you own or are explicitly authorized to assess.
- Do not perform destructive testing against production services.
- Do not access, modify, or disclose another user's data.
- Do not attempt to bypass authentication, CAPTCHA, rate limits, or other access controls.
- Do not conduct denial-of-service attacks.
- Respect the terms and security restrictions of external football federation websites.

## Deployment Recommendations

Production deployments should:

- Use HTTPS through a trusted reverse proxy.
- Restrict PostgreSQL access to trusted networks and services.
- Use dedicated database credentials with the minimum required privileges.
- Store secrets securely and rotate compromised credentials.
- Keep Go, container images, and dependencies updated.
- Configure appropriate network restrictions, timeouts, and resource limits.
- Monitor application logs without exposing secrets or sensitive data.
- Back up PostgreSQL data and verify recovery procedures.
- Serve the portal over https so `PORTAL_COOKIE_SECURE` is on, and keep `GITHUB_CLIENT_SECRET` out of the repository.
- Behind a reverse proxy that overwrites `X-Forwarded-For`, set `TRUST_PROXY=true`. Without it every client shares the proxy's anonymous quota. Never set it without such a proxy.

## Security Updates

Security fixes may include code changes, dependency updates, configuration changes, or deployment guidance.

Relevant security changes should be documented in `CHANGELOG.md` without prematurely disclosing exploitable details.

Thank you for helping keep this project secure.