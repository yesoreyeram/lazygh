# Security policy

## Reporting a vulnerability

Please report vulnerabilities privately through GitHub's
[private vulnerability reporting](https://github.com/yesoreyeram/lazygh/security/advisories/new).
Don't open a public issue. Include steps to reproduce and the version or commit affected.

You'll get an acknowledgement within 5 working days and a fix or mitigation plan once the issue
is confirmed.

## Scope

lazygh handles GitHub tokens and renders untrusted content in your terminal. Token leakage,
terminal escape injection and requests to unexpected hosts are all in scope.
