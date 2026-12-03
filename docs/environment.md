# Project environments

A Job Pod starts from a base image. A real repository also needs its own
dependencies. `athanor env` prepares a bounded environment once and mounts it
into later Job Pods.

## Detect

```bash
./bin/athanor env detect -repo "$HOME/athanor/repos/topic-radar"
```

Python detection covers:

- `requirements.txt` → `python -m pip install --target /env -r requirements.txt`
- `pyproject.toml` → `python -m pip install --target /env .`
- `setup.py` → `python -m pip install --target /env .`

A repository without a dependency manifest needs no setup. Node, Go, Rust, and
JVM setup are reported as unsupported rather than guessed.

## Install

```bash
./bin/athanor env setup -project <project-id>
```

The Core:

1. detects the install command from the project’s repository;
2. creates a host-visible environment directory under
   `job_pod.scratch_host_dir/env/<project-id>`;
3. starts a setup pod with `--network=none`, the package proxy socket, and the
   environment directory mounted writable at `/env`;
4. runs a loopback `socat` bridge from the pod to the package proxy and sets
   `HTTP_PROXY` / `HTTPS_PROXY` for pip;
5. removes the partial environment if setup fails;
6. stops the setup pod.

The package proxy is deny-by-default and allowlists the package registries
from `recipe.NewPackageProxyPolicy` (PyPI, npm, NuGet, Debian, and the other
supported ecosystems). The setup pod never receives a host network, the Podman
socket, or the Core’s credentials.

## Use

Once the environment exists, every Job Pod for that project mounts it
read-only at `/env`. Test and code commands run with:

```sh
PYTHONPATH=/env:${PYTHONPATH}
```

Dependency installation is gated by the project’s Task Contract. `env setup`
refuses when there is no contract, when any required scope is still pending,
or when the contract workspace does not match the project repository. This is
the same approval gate a job start uses.

## Current limits

- Python is the first supported ecosystem.
- The setup pod installs into `/env`; it does not build a per-project image.
- The package proxy allowlist is the registry policy, not a per-package pin.
- The setup command is visible in `env detect`; it is not a model decision.
- A failed setup removes the partial environment so a half-installed tree
  cannot be mistaken for a working one.
