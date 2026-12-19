FROM node:22-alpine AS build
WORKDIR /src
COPY package.json package-lock.json* ./
COPY vendor/ ./vendor/
RUN for i in 1 2 3; do npm ci && break; [ "$i" -eq 3 ] && exit 1; sleep 5; done
COPY . .
RUN npm run build

FROM nginx:1.27-alpine
COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /src/dist /usr/share/nginx/html
EXPOSE 80
