import { BrowserCacheLocation } from '@azure/msal-browser';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { msalConfig } from '../src/services/AuthConfig';
import { dateOnlyFormat, dateTimeFormat, isMidnight } from '../src/services/DateUtils';
import { ErrorCodes, isErrorResponse, PhotoSearchError } from '../src/services/Errors';
import { PhotoService } from '../src/services/PhotoService';

describe('date utilities', () => {
    it('detects UTC midnight down to milliseconds', () => {
        expect(isMidnight(new Date('2024-05-06T00:00:00.000Z'))).toBe(true);
        expect(isMidnight(new Date('2024-05-06T00:00:00.001Z'))).toBe(false);
        expect(isMidnight(new Date('2024-05-06T01:00:00.000Z'))).toBe(false);
    });

    it('formats full dates and date-times in UTC', () => {
        const timestamp = new Date('2024-01-02T03:04:05.000Z');
        expect(dateOnlyFormat.format(timestamp)).toContain('January 2, 2024');
        expect(dateTimeFormat.format(timestamp)).toContain('January 2, 2024');
        expect(dateTimeFormat.format(timestamp)).not.toBe(dateOnlyFormat.format(timestamp));
    });
});

describe('error helpers', () => {
    it('recognizes only string-coded and string-messaged error responses', () => {
        expect(isErrorResponse({
            code: ErrorCodes.VectorDatabaseUnavailable,
            message: 'offline',
        })).toBe(true);
        expect(isErrorResponse({ code: 1, message: 'offline' })).toBe(false);
        expect(isErrorResponse({ code: 'offline' })).toBe(false);
        expect(isErrorResponse(null)).toBe(false);
        expect(isErrorResponse(undefined)).toBe(false);
    });

    it('preserves the API error code and message', () => {
        const error = new PhotoSearchError(ErrorCodes.EmbeddingServerUnavailable, 'embedding offline');
        expect(error).toBeInstanceOf(Error);
        expect(error.code).toBe(ErrorCodes.EmbeddingServerUnavailable);
        expect(error.message).toBe('embedding offline');
    });
});

describe('MSAL configuration', () => {
    it('combines the runtime auth configuration with SPA settings', () => {
        expect(msalConfig.auth).toMatchObject({
            clientId: 'test-client',
            authority: 'https://login.example/',
            scopes: ['photos.read'],
            redirectUri: '/sso-redirect.html',
        });
        expect(msalConfig.system.protocolMode).toBe('OIDC');
        expect(msalConfig.cache.cacheLocation).toBe(BrowserCacheLocation.SessionStorage);
    });
});

describe('PhotoService', () => {
    beforeEach(() => {
        PhotoService.setFilter(undefined);
    });

    it('persists, counts, propagates, and announces filter changes', () => {
        const listener = vi.fn();
        PhotoService.subscribe('photoFilterChanged', listener);
        const before = new Date('2010-02-03T04:05:06.000Z');
        const after = new Date('2011-03-04T05:06:07.000Z');
        const onThisDay = new Date('2001-06-07T08:09:10.000Z');
        const filter = {
            notBefore: before,
            notAfter: after,
            onThisDay,
            minScoreSearch: 0.2,
            minScoreSimilar: 0.8,
        };

        PhotoService.setFilter(filter);

        expect(PhotoService.getFilter()).toEqual(filter);
        expect(PhotoService.filtersCount()).toBe(5);
        expect(JSON.parse(localStorage.getItem('photos.filter') ?? '{}')).toEqual({
            notBefore: before.toJSON(),
            notAfter: after.toJSON(),
            onThisDay: onThisDay.toJSON(),
            minScoreSearch: 0.2,
            minScoreSimilar: 0.8,
        });
        expect(PhotoService.getSearchFilter()).toEqual({
            notBefore: before.valueOf() / 1000,
            notAfter: after.valueOf() / 1000,
            onThisDay: Date.UTC(new Date().getFullYear(), 5, 7) / 1000,
            minScore: 0.2,
        });
        expect(PhotoService.getRecommendFilter()?.minScore).toBe(0.8);
        expect(listener).toHaveBeenCalledTimes(1);
        expect(listener.mock.calls[0][0]).toMatchObject({
            detail: { old: undefined, new: filter },
        });

        PhotoService.unsubscribe('photoFilterChanged', listener);
        PhotoService.setFilter({});
        expect(listener).toHaveBeenCalledTimes(1);
        expect(PhotoService.filtersCount()).toBe(0);
    });

    it('removes persisted and API filters when cleared', () => {
        PhotoService.setFilter({ minScoreSearch: 0.4 });
        PhotoService.setFilter(undefined);

        expect(localStorage.getItem('photos.filter')).toBeNull();
        expect(PhotoService.getFilter()).toBeUndefined();
        expect(PhotoService.getSearchFilter()).toBeUndefined();
        expect(PhotoService.getRecommendFilter()).toBeUndefined();
        expect(PhotoService.filtersCount()).toBe(0);
    });

    it('rehydrates persisted timestamp strings as Dates', async () => {
        localStorage.setItem('photos.filter', JSON.stringify({
            notBefore: '2022-01-02T03:04:05.000Z',
            notAfter: '2022-03-04T05:06:07.000Z',
            onThisDay: '2000-06-07T08:09:10.000Z',
            minScoreSearch: 0.15,
            minScoreSimilar: 0.75,
        }));
        vi.resetModules();

        const { PhotoService: reloaded } = await import('../src/services/PhotoService');
        expect(reloaded.getFilter()?.notBefore).toBeInstanceOf(Date);
        expect(reloaded.getFilter()?.notBefore?.toISOString()).toBe('2022-01-02T03:04:05.000Z');
        expect(reloaded.getFilter()?.notAfter?.toISOString()).toBe('2022-03-04T05:06:07.000Z');
        expect(reloaded.getFilter()?.onThisDay?.toISOString()).toBe('2000-06-07T08:09:10.000Z');
        expect(reloaded.getSearchFilter()?.minScore).toBe(0.15);
    });
});
