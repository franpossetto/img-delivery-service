import { defineConfig } from 'astro/config';
import starlight from '@astrojs/starlight';

export default defineConfig({
  integrations: [
    starlight({
      title: 'img-delivery-service',
      description: 'Stateless multi-app Go + libvips image processing and S3/R2 delivery pipeline.',
      sidebar: [
        {
          label: 'Quickstarts',
          items: [
            { label: 'Use as API', slug: 'quickstart/api' },
            { label: 'Self-Host in 1 Click', slug: 'quickstart/self-host' },
          ],
        },
        {
          label: 'Guides',
          items: [
            { label: 'Storage Providers', slug: 'guides/storage-providers' },
            { label: 'Memory & Format Tuning', slug: 'guides/tuning' },
            { label: 'TypeScript SDK', slug: 'guides/sdk-ts' },
          ],
        },
        {
          label: 'Reference',
          items: [{ label: 'HTTP API Reference', slug: 'reference/api' }],
        },
      ],
    }),
  ],
});
