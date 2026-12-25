# syntax=docker/dockerfile:1.6
FROM node:26-alpine AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
# Names the version in error reports.
ARG VITE_RELEASE=dev
RUN npm run build

# The Debian variant gets security updates sooner than the Alpine ones, which
# carried critical advisories for months.
FROM nginx:1.31-trixie
COPY nginx/nginx.conf nginx/security-headers.conf nginx/security-headers-embed.conf /etc/nginx/
COPY nginx/default.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/dist /usr/share/nginx/html
EXPOSE 8080
USER 101
ENTRYPOINT ["nginx", "-g", "daemon off;"]
