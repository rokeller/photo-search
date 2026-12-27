import '@testing-library/jest-dom/vitest';
import { cleanup } from '@testing-library/react';
import React from 'react';
import { afterEach, beforeEach, vi } from 'vitest';

const testRuntime = vi.hoisted(() => ({
    authenticated: true,
    msal: {
        getAllAccounts: vi.fn(() => []),
        acquireTokenSilent: vi.fn(async () => ({ accessToken: 'test-token' })),
        acquireTokenRedirect: vi.fn(async () => undefined),
        loginRedirect: vi.fn(async () => undefined),
        getActiveAccount: vi.fn(() => ({})),
        getAccount: vi.fn(() => ({})),
        setActiveAccount: vi.fn(),
        clearCache: vi.fn(async () => undefined),
    },
}));

globalThis.photoSearch = {
    auth: {
        clientId: 'test-client',
        authority: 'https://login.example/',
        scopes: ['photos.read'],
    },
};

vi.mock('@azure/msal-react', () => ({
    useMsal: () => ({ instance: testRuntime.msal }),
    AuthenticatedTemplate: ({ children }: React.PropsWithChildren) =>
        testRuntime.authenticated ? <>{children}</> : null,
    UnauthenticatedTemplate: ({ children }: React.PropsWithChildren) =>
        testRuntime.authenticated ? null : <>{children}</>,
    MsalProvider: ({ children }: React.PropsWithChildren) => <>{children}</>,
}));

export { testRuntime };

beforeEach(() => {
    testRuntime.authenticated = true;
    testRuntime.msal.getAllAccounts.mockReset().mockReturnValue([]);
    testRuntime.msal.acquireTokenSilent.mockReset().mockResolvedValue({ accessToken: 'test-token' });
    testRuntime.msal.acquireTokenRedirect.mockReset().mockResolvedValue(undefined);
    testRuntime.msal.loginRedirect.mockReset().mockResolvedValue(undefined);
    testRuntime.msal.getActiveAccount.mockReset().mockReturnValue({});
    testRuntime.msal.getAccount.mockReset().mockReturnValue({});
    testRuntime.msal.setActiveAccount.mockReset();
    testRuntime.msal.clearCache.mockReset().mockResolvedValue(undefined);

    localStorage.clear();
    globalThis.photoSearch = {
        auth: {
            clientId: 'test-client',
            authority: 'https://login.example/',
            scopes: ['photos.read'],
        },
    };
    Object.defineProperty(navigator, 'permissions', {
        configurable: true,
        value: {
            query: vi.fn().mockResolvedValue({ state: 'denied' }),
        },
    });
    Object.defineProperty(navigator, 'clipboard', {
        configurable: true,
        value: {
            writeText: vi.fn().mockResolvedValue(undefined),
        },
    });
    Object.defineProperty(URL, 'createObjectURL', {
        configurable: true,
        value: vi.fn(() => 'blob:photo'),
    });
    Object.defineProperty(URL, 'revokeObjectURL', {
        configurable: true,
        value: vi.fn(),
    });
    window.scrollTo = vi.fn();
});

afterEach(() => {
    cleanup();
    vi.unstubAllGlobals();
});
