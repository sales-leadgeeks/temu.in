# syntax=docker/dockerfile:1.6
FROM node:26-alpine AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci
COPY . .
RUN npm run build

# Runs as an ordinary user (uid 101) and listens on 8080.
FROM nginxinc/nginx-unprivileged:1.30-alpine
COPY nginx/security-headers.conf /etc/nginx/security-headers.conf
COPY nginx/default.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/dist /usr/share/nginx/html
EXPOSE 8080
# Already the default of the base image; explicit so scanners see it.
USER 101
CMD ["nginx", "-g", "daemon off;"]
