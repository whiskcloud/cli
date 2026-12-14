FROM node:24-trixie-slim AS build
WORKDIR /app
COPY package.json package-lock.json ./
RUN --mount=type=cache,target=/root/.npm npm ci
COPY tsconfig.json build.mjs ./
COPY src ./src
COPY web ./web
RUN npm run build

FROM gcr.io/distroless/nodejs24-debian13:nonroot
ENV PATH=/nodejs/bin:/usr/local/bin:/usr/bin:/bin
ENV NODE_ENV=production
ENV NODE_OPTIONS=--enable-source-maps
WORKDIR /app
COPY --from=build /app/dist ./dist
COPY package.json ./
COPY drizzle ./drizzle
USER nonroot
EXPOSE 8080
CMD ["dist/index.js"]
