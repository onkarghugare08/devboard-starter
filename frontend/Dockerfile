# syntax=docker/dockerfile:1
# ---- Stage 1: build the static bundle ----
FROM node:22-alpine AS build

WORKDIR /app

# Lockfile first so the dependency layer is cached until it changes.
# `npm ci` installs exactly what package-lock.json says (reproducible builds).
COPY package.json package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci --legacy-peer-deps

COPY . .
RUN npm run build

# ---- Stage 2: serve with nginx ----
# A Vite build is just static files, so the runtime needs no Node.js and no
# node_modules — only a web server. The "unprivileged" image runs as a
# non-root user and listens on 8080 instead of 80.
FROM nginxinc/nginx-unprivileged:1.28-alpine

# Where nginx forwards /api/*. Same service name in docker-compose and in
# Kubernetes (Service "backend"), so the default works in both.
ENV BACKEND_URL=http://backend:8080

# Files in /etc/nginx/templates are run through envsubst at container start,
# which fills in ${BACKEND_URL}.
COPY nginx/default.conf.template /etc/nginx/templates/default.conf.template
COPY --from=build /app/dist /usr/share/nginx/html

EXPOSE 8080
