FROM node:22-alpine AS builder
WORKDIR /app

ARG VITE_API_BASE_URL=""
ARG VITE_BASE_PATH="/"
ENV VITE_API_BASE_URL=${VITE_API_BASE_URL}
ENV VITE_BASE_PATH=${VITE_BASE_PATH}

COPY package.json package-lock.json ./
RUN npm ci

COPY . .
RUN npm run build

FROM nginx:1.27-alpine
ENV CSP_CONNECT_SRC="'self' https: http://localhost:*"

COPY --from=builder /app/dist /usr/share/nginx/html
COPY nginx.conf /etc/nginx/templates/default.conf.template

EXPOSE 80
