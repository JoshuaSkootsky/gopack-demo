# Security Policy

## Supported versions

gopack is in early development and has no released versions yet. Security fixes are made on the `main` branch.

## Reporting a vulnerability

Please do not open a public issue for security problems.

Use GitHub's private vulnerability reporting on this repository: open the **Security** tab and choose **Report a vulnerability**. Include:

- a description of the issue and the impact you believe it has;
- the commit or version affected;
- steps to reproduce, if possible;
- any suggested fix or mitigation.

You can expect an initial response within about a week. Credit will be given in the release notes unless you prefer otherwise.

## Threat model and current limitations

gopack is a build tool, not a security boundary for untrusted input.

- `RUN` steps execute inside user and mount namespaces as mapped, unprivileged host UIDs, which limits their access to the host.
- **Not yet implemented:** seccomp filtering, cgroup-enforced resource limits (memory, pids, CPU), and network namespace isolation for `RUN`. A hostile Dockerfile can currently reach host services over the network and consume host resources.
- Base images, layers, and build contexts are treated as potentially malicious data. Tar extraction, whiteout handling, and overlayfs use are all in scope for security review.

Do not build untrusted Dockerfiles with gopack until the sandboxing roadmap items above are complete.
