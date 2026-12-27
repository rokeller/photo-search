import { InteractionRequiredAuthError } from '@azure/msal-browser';
import { act, renderHook } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ErrorCodes, PhotoSearchError } from '../src/services/Errors';
import { useHttp } from '../src/services/Http';
import { PhotoService } from '../src/services/PhotoService';
import { testRuntime } from './setup';

describe('HTTP service', () => {
    beforeEach(() => {
        PhotoService.setFilter(undefined);
        testRuntime.msal.getAllAccounts.mockReturnValue([]);
        testRuntime.msal.acquireTokenSilent.mockResolvedValue({ accessToken: 'test-token' });
    });

    it('builds photo URLs safely with optional widths', () => {
        const { result } = renderHook(() => useHttp(testRuntime.msal));

        expect(result.current.current.getPhotoSrc('id/with spaces')).toBe('/api/v1/photos/id%2Fwith%20spaces');
        expect(result.current.current.getPhotoSrc('id', 320)).toBe('/api/v1/photos/id/320');
    });

    it('sends authenticated search and recommendation requests with the current filters', async () => {
        const fetchMock = vi.fn()
            .mockResolvedValueOnce(new Response('{"items":[]}', { status: 200 }))
            .mockResolvedValueOnce(new Response('{"items":[]}', { status: 202 }));
        vi.stubGlobal('fetch', fetchMock);
        const filter = { minScoreSearch: 0.2, minScoreSimilar: 0.7 };
        PhotoService.setFilter(filter);
        const { result } = renderHook(() => useHttp(testRuntime.msal));

        await act(async () => {
            await result.current.current.search({ query: 'red fox', limit: 12, offset: 24 });
            await result.current.current.recommend({ photoId: 'photo/1', limit: 12, offset: 12 });
        });

        expect(fetchMock).toHaveBeenCalledTimes(2);
        const [searchUrl, searchInit] = fetchMock.mock.calls[0];
        expect(searchUrl).toBe('/api/v1/photos/search');
        expect(searchInit?.method).toBe('POST');
        expect(searchInit?.headers).toMatchObject({
            'content-type': 'application/json',
            authorization: 'Bearer test-token',
        });
        expect(JSON.parse(String(searchInit?.body))).toMatchObject({
            query: 'red fox',
            limit: 12,
            offset: 24,
            filter: { minScore: 0.2 },
        });

        const [recommendUrl, recommendInit] = fetchMock.mock.calls[1];
        expect(recommendUrl).toBe('/api/v1/photos/recommend');
        expect(JSON.parse(String(recommendInit?.body))).toMatchObject({
            id: 'photo/1',
            limit: 12,
            offset: 12,
            filter: { minScore: 0.7 },
        });
    });

    it('returns photo blob URLs and removes photos from the index', async () => {
        const fetchMock = vi.fn()
            .mockResolvedValueOnce(new Response(new Blob(['jpeg']), { status: 200 }))
            .mockResolvedValueOnce(new Response(null, { status: 202 }));
        vi.stubGlobal('fetch', fetchMock);
        const { result } = renderHook(() => useHttp(testRuntime.msal));

        await act(async () => {
            await expect(result.current.current.getPhoto('photo id', 128)).resolves.toBe('blob:photo');
            await expect(result.current.current.removeFromIndex('photo id')).resolves.toBeUndefined();
        });

        expect(URL.createObjectURL).toHaveBeenCalledTimes(1);
        expect(fetchMock.mock.calls[0][0]).toBe('/api/v1/photos/photo%20id/128');
        expect(fetchMock.mock.calls[1][0]).toBe('/api/v1/photos/photo id/index');
        expect(fetchMock.mock.calls[1][1]?.method).toBe('DELETE');
    });

    it('translates structured service errors and reports HTTP failures', async () => {
        const fetchMock = vi.fn()
            .mockResolvedValueOnce(new Response('server detail', { status: 500 }))
            .mockResolvedValueOnce(new Response(JSON.stringify({
                code: ErrorCodes.VectorDatabaseUnavailable,
                message: 'database offline',
            }), { status: 503 }))
            .mockResolvedValueOnce(new Response('{"error":"upstream failure"}', { status: 503 }))
            .mockResolvedValueOnce(new Response('', { status: 404 }));
        vi.stubGlobal('fetch', fetchMock);
        const { result } = renderHook(() => useHttp(testRuntime.msal));

        await expect(result.current.current.search({ query: 'x' }))
            .rejects.toThrow('request failed (status 500): server detail');
        await expect(result.current.current.search({ query: 'x' }))
            .rejects.toMatchObject({
                code: ErrorCodes.VectorDatabaseUnavailable,
                message: 'database offline',
            } satisfies Partial<PhotoSearchError>);
        await expect(result.current.current.search({ query: 'x' }))
            .rejects.toThrow('request failed (status 503): upstream failure');
        await expect(result.current.current.search({ query: 'x' }))
            .rejects.toThrow('unknown error: 404');
    });

    it('fails clearly when token acquisition cannot continue', async () => {
        const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
        const fetchMock = vi.fn();
        vi.stubGlobal('fetch', fetchMock);
        testRuntime.msal.acquireTokenSilent.mockRejectedValue(new Error('silent failure'));
        const { result } = renderHook(() => useHttp(testRuntime.msal));

        await expect(result.current.current.search({ query: 'x' }))
            .rejects.toThrow('failed to acquire access token');
        expect(fetchMock).not.toHaveBeenCalled();
        expect(warn).toHaveBeenCalled();
    });

    it('falls back to redirect for interaction-required token errors', async () => {
        const debug = vi.spyOn(console, 'debug').mockImplementation(() => undefined);
        vi.spyOn(console, 'warn').mockImplementation(() => undefined);
        vi.stubGlobal('fetch', vi.fn());
        testRuntime.msal.acquireTokenSilent.mockRejectedValue(
            new InteractionRequiredAuthError('interaction_required', 'login required'),
        );
        const { result } = renderHook(() => useHttp(testRuntime.msal));

        await expect(result.current.current.search({ query: 'x' }))
            .rejects.toThrow('failed to acquire access token');
        expect(testRuntime.msal.acquireTokenRedirect).toHaveBeenCalledTimes(1);
        expect(debug).toHaveBeenCalledTimes(2);
    });

    it('uses the first active account and requested auth scopes', async () => {
        const account = { homeAccountId: 'account-1' };
        testRuntime.msal.getAllAccounts.mockReturnValue([account]);
        vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('{"items":[]}', { status: 200 })));
        const { result } = renderHook(() => useHttp(testRuntime.msal));

        await act(async () => {
            await result.current.current.search({ query: 'x' });
        });

        expect(testRuntime.msal.acquireTokenSilent).toHaveBeenCalledWith({
            scopes: ['photos.read'],
            account,
        });
    });
});
