# Developer portal

Angular app for the API Brasileirão developer portal. The Go process in
`cmd/portal` serves the production build and the `/auth` and `/portal/api`
routes. See the "API keys and the developer portal" section of the root README.

```sh
npm ci
npx ng serve           # http://localhost:4200, proxies to the portal on :8081
npx ng test --watch=false
npx ng build           # writes dist/web/browser
```
