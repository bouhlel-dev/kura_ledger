# syntax=docker/dockerfile:1

# Build the dashboard's static bundle, then serve it with nginx, which also
# proxies the API on the same origin (see deploy/nginx.conf).

# --- build ------------------------------------------------------------------
FROM node:22-alpine AS build
WORKDIR /app

# Install the workspace dependencies from the lockfile. Copying only the
# manifests first keeps this layer cached across source changes.
COPY package.json package-lock.json ./
COPY packages/ui-theme/package.json ./packages/ui-theme/package.json
COPY web/package.json ./web/package.json
RUN npm ci

COPY packages/ui-theme ./packages/ui-theme
COPY web ./web

# Generates the theme, then type-checks and bundles the app.
RUN npm run build

# --- runtime ----------------------------------------------------------------
FROM nginx:1.27-alpine
COPY deploy/nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/web/dist /usr/share/nginx/html
EXPOSE 80
