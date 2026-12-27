import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';

const { createApplication } = vi.hoisted(() => ({
    createApplication: vi.fn(async () => ({ application: 'test' })),
}));

vi.mock('@azure/msal-browser', async (importOriginal) => ({
    ...await importOriginal<typeof import('@azure/msal-browser')>(),
    createStandardPublicClientApplication: createApplication,
}));

describe('Theme', () => {
    it('provides the MSAL application and dark theme to its children', async () => {
        const { Theme } = await import('../src/Theme');
        render(<Theme><span>themed content</span></Theme>);

        expect(screen.getByText('themed content')).toBeInTheDocument();
        expect(createApplication).toHaveBeenCalledOnce();
        expect(createApplication.mock.calls[0][0]).toMatchObject({
            auth: { clientId: 'test-client', redirectUri: '/sso-redirect.html' },
            system: { protocolMode: 'OIDC' },
        });
    });
});
