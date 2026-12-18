# helm-mcp-lib

Library chart with the common setup of Giant Swarm MCP servers, such as mcp-oauth's OAUTH_* environment and its secret files.

**Homepage:** <https://github.com/giantswarm/helm-mcp-lib>

## Source Code

* <https://github.com/giantswarm/helm-mcp-lib>

## CI values

`ci/ci-values.yaml` holds the values the CI render (`helm template` in app-build-suite) needs beyond the defaults, such as a `required` value without a default.
