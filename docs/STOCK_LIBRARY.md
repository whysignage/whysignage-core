# Optional photo and video sources

Set PEXELS_API_KEY and/or PIXABAY_API_KEY in the server process environment, then restart. Keep keys out of browser configuration, manifests and source control. The Media Library shows only configured providers to users with media.write. With neither key present, the panel stays hidden.

Choose Photos or Videos, enter a search, review the creator link and license and import one selection. Advanced mode adds provider and orientation. Imported files use the ordinary upload pipeline and carry source, asset ID and author tags. The browser requests previews from the provider. The search text goes to the selected provider via the server. Do not send personal data in queries.

The search cache and quotas are local to a server process. Cache entries and import tokens are scoped by workspace and user for 24 hours. Limits are 160 new searches per provider per rolling hour and 600 per day, up to 8 results per request, and 32 MiB per download. Use a single instance during evaluation. Restarts clear memory and replicas do not coordinate quotas. Verify provider requirements before deploying at scale.

Supported downloads are JPEG, PNG and MP4 on approved hosts. Redirects and unsupported CDNs are refused. Provider licensing and any necessary releases remain the operator’s responsibility. See [Pexels](https://www.pexels.com/license/) and [Pixabay](https://pixabay.com/service/license-summary/).
