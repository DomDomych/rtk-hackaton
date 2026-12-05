FROM node:22-alpine AS build
WORKDIR /app
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci
COPY frontend/ .
COPY docs/openapi.json /docs/openapi.json
RUN npm run build

FROM node:22-alpine
WORKDIR /app
COPY --from=build /app/dist ./dist
COPY frontend/server.mjs ./
USER node
ENTRYPOINT ["node", "server.mjs"]
