import { copyFile, mkdir, writeFile } from 'node:fs/promises';
import { createRequire } from 'node:module';
import { resolve } from 'node:path';

const require = createRequire(import.meta.url);
const swagger = require('swagger-ui-dist');
const source = swagger.getAbsoluteFSPath();
const destination = resolve(import.meta.dirname, '../dist/api-docs');
await mkdir(destination, { recursive: true });
for (const file of ['swagger-ui-bundle.js', 'swagger-ui.css']) {
  await copyFile(resolve(source, file), resolve(destination, file));
}
await copyFile(resolve(import.meta.dirname, '../../docs/openapi.json'), resolve(destination, 'openapi.json'));
await writeFile(resolve(destination, 'index.html'), `<!doctype html>
<html lang="ru"><head><meta charset="UTF-8"><meta name="viewport" content="width=device-width, initial-scale=1.0"><title>XStack API · Swagger UI</title><link rel="stylesheet" href="/api-docs/swagger-ui.css"></head>
<body><div id="swagger-ui"></div><script src="/api-docs/swagger-ui-bundle.js"></script><script>SwaggerUIBundle({url:'/api-docs/openapi.json',dom_id:'#swagger-ui',deepLinking:true,presets:[SwaggerUIBundle.presets.apis],layout:'BaseLayout'});</script></body></html>`);
