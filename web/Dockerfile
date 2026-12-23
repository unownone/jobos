FROM node:24.24.0-bookworm-slim AS destiny
WORKDIR /destiny
COPY package.json package-lock.json ./
COPY scripts/fetch-destiny.sh ./scripts/fetch-destiny.sh
RUN sh scripts/fetch-destiny.sh

FROM node:22-alpine AS build
WORKDIR /src
COPY package.json package-lock.json* ./
COPY --from=destiny /destiny/vendor/ ./vendor/
RUN for i in 1 2 3; do npm ci && break; [ "$i" -eq 3 ] && exit 1; sleep 5; done
COPY . .
ARG VITE_POSTHOG_KEY=
ARG VITE_POSTHOG_HOST=
ARG VITE_POSTHOG_SESSION_RECORDING=
ENV VITE_POSTHOG_KEY=$VITE_POSTHOG_KEY \
    VITE_POSTHOG_HOST=$VITE_POSTHOG_HOST \
    VITE_POSTHOG_SESSION_RECORDING=$VITE_POSTHOG_SESSION_RECORDING
RUN npm run build

FROM nginx:1.27-alpine
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /src/dist /usr/share/nginx/html
EXPOSE 80
