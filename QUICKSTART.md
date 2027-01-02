# Quickstart

Run IANN in Docker on port 8080.

```bash
IMAGE=ghcr.io/rhysmeister/iamnotnagios:1.0.0-rc.1

# Write the starter config to ./conf
mkdir -p conf
docker run --rm --user "$(id -u)" -v "$PWD/conf:/etc/iann" $IMAGE init /etc/iann

# Start IANN
docker run -d --name iann -p 8080:8080 \
  -v "$PWD/conf:/etc/iann" \
  -v iann-data:/var/lib/iann \
  $IMAGE

# Show the first admin password
docker logs iann
```

Open http://localhost:8080 and sign in as `admin`.

## Remove the demo hosts

```bash
# IANN reloads on its own
rm conf/conf.d/demo.yaml
```

## Stop and clean up

```bash
# Remove the container
docker rm -f iann

# Delete the data too
docker volume rm iann-data
```

Full documentation: **Documentation** in the IANN sidebar.
