# Installation

## Docker Compose

Use the [Quick Start](../README.md#quick-start) in a fresh checkout. Docker Compose starts the API and two PostgreSQL services. The API binds to loopback. Use `docker compose --env-file deploy/docker/.env -f deploy/docker/compose.yaml ps` to list project containers.

Run `docker compose --env-file deploy/docker/.env -f deploy/docker/compose.yaml down` to stop the stack. Add `--volumes` only when discarding the databases from a disposable evaluation.

The [Ubuntu platform guide](ubuntu-cloud-platform.md) covers the experimental provisioner and edge profiles. Review [Security](security.md) before enabling Docker socket access or publishing an endpoint.

## Kubernetes

Deploy the API with the chart in `deploy/helm/nbase`. Build the API image from `apps/api`. Load it into your local cluster or use a registry you control, then set `image.repository` and `image.tag` to match. Create a Secret in the release namespace with `DATABASE_URL` and `NBASE_API_KEY` and set `existingSecret` to its name. Use a PostgreSQL connection that can run the API's metadata migrations.

```sh
helm lint deploy/helm/nbase
helm template nbase deploy/helm/nbase -f values.local.yaml
helm upgrade --install nbase deploy/helm/nbase -n nbase -f values.local.yaml --wait
kubectl -n nbase port-forward service/nbase-api 8080:8080
```

Keep the port-forward running. In a second terminal, verify that the API is ready to serve requests:

```sh
curl -fsS --max-time 10 http://127.0.0.1:8080/readyz
```

Expect HTTP `200`. If the check fails, confirm the port-forward is still running and check Pod readiness and the Service's EndpointSlices:

```sh
kubectl -n nbase get pods -l app=nbase-api
kubectl -n nbase describe endpointslices -l kubernetes.io/service-name=nbase-api
```

Look for at least one endpoint with `Ready: true`. If there are no endpoints, check that the Service selector matches the Pod labels. If endpoints exist but none are ready, inspect the Pod events for readiness probe failures and check the API logs. A port-forward to a Service connects to one selected Pod; it does not verify routing through the Service's ClusterIP.

Create the namespace before provisioning the Secret. The chart covers the API and its internal Service. Configure ingress, TLS, policies and database availability at the cluster level.

## Optional Core features

The base stack is sufficient for the dashboard and project administration. To enable the Core data APIs, set `NBASE_CORE_BACKEND=enabled` and generate a separate `NBASE_CORE_KEY`. Review the configuration guide before enabling the Docker worker profile.

Supabase provisioning is experimental and disabled by default. Enable its profile only on an isolated evaluation host. The standard Compose and Helm installation paths work without Supavisor.
