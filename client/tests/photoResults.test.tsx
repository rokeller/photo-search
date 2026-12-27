import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { toast } from 'react-toastify';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { LIMIT } from '../src/components/PhotoCommon';
import { SearchPhotoResults } from '../src/components/PhotoResults';
import { SearchPhotoResultsBatch, SimilarPhotoResultsBatch } from '../src/components/PhotoResultsBatch';

describe('photo result batches', () => {
    beforeEach(() => {
        window.scrollTo = vi.fn();
    });

    it('renders an empty search result and requests no further pages', async () => {
        const fetchMock = vi.fn().mockResolvedValue(new Response('{"items":[]}', { status: 200 }));
        vi.stubGlobal('fetch', fetchMock);
        const onNoMore = vi.fn();
        render(
            <MemoryRouter>
                <SearchPhotoResultsBatch offset={0} onNoMore={onNoMore} showPhoto={vi.fn()} input={{ query: 'forest' }} />
            </MemoryRouter>,
        );

        expect(await screen.findByText(/No photos found/)).toBeInTheDocument();
        await waitFor(() => expect(onNoMore).toHaveBeenCalledOnce());
        expect(JSON.parse(String(fetchMock.mock.calls[0][1]?.body))).toMatchObject({ query: 'forest', offset: 0 });
    });

    it('shows a photo tile and forwards a photo-view action', async () => {
        const fetchMock = vi.fn()
            .mockResolvedValueOnce(new Response(JSON.stringify({
                items: [{ id: 'photo-1', path: '/forest.jpg', timestamp: 1700000000 }],
            }), { status: 200 }))
            .mockResolvedValue(new Response(new Blob(['photo']), { status: 200 }));
        vi.stubGlobal('fetch', fetchMock);
        const onNoMore = vi.fn();
        const showPhoto = vi.fn();
        render(
            <MemoryRouter>
                <SearchPhotoResultsBatch offset={0} onNoMore={onNoMore} showPhoto={showPhoto} input={{ query: 'forest' }} />
            </MemoryRouter>,
        );

        const image = await screen.findByRole('img', { name: '/forest.jpg' });
        await waitFor(() => expect(onNoMore).toHaveBeenCalledOnce());
        expect(screen.getByText('1')).toBeInTheDocument();
        expect(screen.getByTitle('Date/time of the photo')).toBeInTheDocument();
        fireEvent.click(image);
        expect(showPhoto).toHaveBeenCalledWith('photo-1');
    });

    it('shows search and recommendation errors through toast notifications', async () => {
        const toastError = vi.spyOn(toast, 'error').mockImplementation(() => 'toast-id');
        const fetchMock = vi.fn()
            .mockResolvedValueOnce(new Response(JSON.stringify({
                code: 'embedding_server_unavailable',
                message: 'offline',
            }), { status: 503 }))
            .mockResolvedValueOnce(new Response(JSON.stringify({
                code: 'vector_database_unavailable',
                message: 'offline',
            }), { status: 503 }));
        vi.stubGlobal('fetch', fetchMock);

        const searchNoMore = vi.fn();
        const search = render(
            <MemoryRouter>
                <SearchPhotoResultsBatch offset={0} onNoMore={searchNoMore} showPhoto={vi.fn()} input={{ query: 'lake' }} />
            </MemoryRouter>,
        );
        expect(await screen.findByText(/No photos found/)).toBeInTheDocument();
        expect(toastError).toHaveBeenCalledOnce();
        search.unmount();

        const recommendNoMore = vi.fn();
        render(
            <MemoryRouter>
                <SimilarPhotoResultsBatch offset={0} onNoMore={recommendNoMore} showPhoto={vi.fn()} input={{ photoId: 'seed' }} />
            </MemoryRouter>,
        );
        expect(await screen.findByText(/No photos found/)).toBeInTheDocument();
        expect(toastError).toHaveBeenCalledTimes(2);
    });
});

describe('photo result collections', () => {
    it('opens and closes the full-photo dialog from a result tile', async () => {
        const fetchMock = vi.fn((input: RequestInfo | URL) => {
            if (String(input) === '/api/v1/photos/search') {
                return Promise.resolve(new Response(JSON.stringify({
                    items: [{ id: 'photo-1', path: '/forest.jpg' }],
                }), { status: 200 }));
            }
            return Promise.resolve(new Response(new Blob(['photo']), { status: 200 }));
        });
        vi.stubGlobal('fetch', fetchMock);
        render(
            <MemoryRouter>
                <SearchPhotoResults query='forest' />
            </MemoryRouter>,
        );

        fireEvent.click(await screen.findByRole('img', { name: '/forest.jpg' }));
        expect(await screen.findByRole('button', { name: 'close' })).toBeInTheDocument();
        await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(3));
        fireEvent.click(screen.getByRole('button', { name: 'close' }));
        await waitFor(() => expect(screen.queryByRole('button', { name: 'close' })).not.toBeInTheDocument());
    });

    it('loads another page on scroll and stops after a short page', async () => {
        const fullPage = {
            items: Array.from({ length: LIMIT }, (_, index) => ({
                id: `photo-${index}`,
                path: `/photo-${index}.jpg`,
            })),
        };
        const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
            if (String(input) === '/api/v1/photos/search') {
                const request = JSON.parse(String(init?.body)) as { offset: number };
                return Promise.resolve(new Response(JSON.stringify({
                    items: request.offset === 0 ? fullPage.items : [],
                }), { status: 200 }));
            }
            return Promise.resolve(new Response(new Blob(['photo']), { status: 200 }));
        });
        vi.stubGlobal('fetch', fetchMock);
        Object.defineProperty(window, 'innerHeight', { configurable: true, value: 800 });
        Object.defineProperty(window, 'scrollY', { configurable: true, value: 200 });
        Object.defineProperty(document.body, 'offsetHeight', { configurable: true, value: 1000 });
        render(
            <MemoryRouter>
                <SearchPhotoResults query='many' />
            </MemoryRouter>,
        );

        await waitFor(() => expect(fetchMock.mock.calls.filter(
            ([url]) => String(url) === '/api/v1/photos/search')).toHaveLength(1));
        fireEvent.scroll(window);
        await waitFor(() => expect(fetchMock.mock.calls.filter(
            ([url]) => String(url) === '/api/v1/photos/search')).toHaveLength(2));

        fireEvent.scroll(window);
        await waitFor(() => expect(fetchMock.mock.calls.filter(
            ([url]) => String(url) === '/api/v1/photos/search')).toHaveLength(2));
    });
});
