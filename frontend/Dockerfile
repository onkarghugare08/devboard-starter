# syntax=docker/dockerfile:1

# ---- Stage 1: build the static bundle ----
FROM node:24-alpine AS build

WORKDIR /app

COPY package.json package-lock.json ./
RUN npm ci --legacy-peer-deps

COPY . .
RUN npm run build

# ---- Stage 2: serve static files with unprivileged nginx ----
# No Node.js, no node_modules, no dev server at runtime. Runs as UID 101.
FROM nginxinc/nginx-unprivileged:1.31-alpine

# The upstream tag can lag Alpine security fixes, so pull patched OS packages
# at build time (rebuilt on every CI run).
USER root
RUN apk upgrade --no-cache

# Where /api/* is proxied to. Override per environment if the Service name differs.
ENV BACKEND_URL=http://backend:8080

COPY nginx/default.conf.template /etc/nginx/templates/default.conf.template
COPY --from=build /app/dist /usr/share/nginx/html

USER 101
EXPOSE 4173
