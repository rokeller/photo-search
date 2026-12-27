import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it, vi } from 'vitest';
import { ConfirmActionDialog } from '../src/components/ConfirmActionDialog';
import { Copyable } from '../src/components/Copyable';
import { NoPhotosFound } from '../src/components/NoPhotosFound';
import PerfectCentered from '../src/components/PerfectCentered';
import PhotoContainer from '../src/components/PhotoContainer';
import { PhotoIndex } from '../src/components/PhotoIndex';
import { PhotoPath } from '../src/components/PhotoPath';
import { PhotoTimestamp } from '../src/components/PhotoTimestamp';
import PhotoWithRetry from '../src/components/PhotoWithRetry';
import { RecommendError } from '../src/components/RecommendError';
import { SearchError } from '../src/components/SearchError';
import { dateOnlyFormat, dateTimeFormat } from '../src/services/DateUtils';
import { ErrorCodes } from '../src/services/Errors';

describe('basic photo components', () => {
    it('renders the centered empty state and photo index', () => {
        render(<PerfectCentered><NoPhotosFound /><PhotoIndex index={4} /></PerfectCentered>);

        expect(screen.getByText(/No photos found/)).toBeInTheDocument();
        expect(screen.getByText('5')).toBeInTheDocument();
    });

    it('shows a photo path and a timestamp in date-only or date-time form', () => {
        render(
            <>
                <PhotoPath path='/photos/summer trip.jpg' />
                <PhotoTimestamp timestamp={new Date('2024-06-07T01:02:03Z')} dateOnly />
                <PhotoTimestamp timestamp={new Date('2024-06-10T10:11:12Z')} dateOnly={false} />
            </>,
        );

        expect(screen.getByTitle('/photos/summer trip.jpg')).toHaveTextContent('/photos/summer trip.jpg');
        expect(screen.getAllByTitle('Date/time of the photo')).toHaveLength(2);
        const timestamps = screen.getAllByTitle('Date/time of the photo');
        expect(timestamps[0]).toHaveTextContent(dateOnlyFormat.format(new Date('2024-06-07T00:00:00Z')));
        expect(timestamps[1]).toHaveTextContent(dateTimeFormat.format(new Date('2024-06-10T10:11:12Z')));
    });

    it('renders retry, preview, and full-photo states and forwards clicks', () => {
        const retry = vi.fn();
        const onClick = vi.fn();
        const { rerender } = render(
            <PhotoWithRetry preview photoUrl={undefined} onRetry={retry} />,
        );

        expect(screen.getByText('Failed to load preview.')).toBeInTheDocument();
        fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
        expect(retry).toHaveBeenCalledOnce();

        rerender(<PhotoWithRetry preview photoUrl='/preview.jpg' details={{ id: '1', path: '/one.jpg' }} onClick={onClick} />);
        fireEvent.click(screen.getByTitle('/one.jpg'));
        expect(onClick).toHaveBeenCalledOnce();

        rerender(<PhotoWithRetry preview={false} photoUrl='/full.jpg' onClick={onClick} />);
        fireEvent.click(screen.getByRole('img'));
        expect(onClick).toHaveBeenCalledTimes(2);

        rerender(<PhotoWithRetry preview photoUrl={undefined} />);
        expect(screen.queryByRole('button', { name: 'Retry' })).not.toBeInTheDocument();
    });

    it('renders search and recommendation error codes only for structured errors', () => {
        const { rerender } = render(<SearchError error={{
            code: ErrorCodes.EmbeddingServerUnavailable,
            message: 'offline',
        }} />);
        expect(screen.getByText(ErrorCodes.EmbeddingServerUnavailable)).toBeInTheDocument();
        expect(screen.getByText(/Search is not available/)).toBeInTheDocument();

        rerender(<RecommendError error={new Error('network')} />);
        expect(screen.getByText(/Recommendations are not available/)).toBeInTheDocument();
        expect(screen.getByText('Error:')).toBeInTheDocument();
        expect(screen.queryByText(ErrorCodes.EmbeddingServerUnavailable)).not.toBeInTheDocument();
    });
});

describe('interactive primitives', () => {
    it('forwards confirmation choices and uses default button labels', async () => {
        const onYes = vi.fn();
        const onNo = vi.fn();
        const { rerender } = render(
            <ConfirmActionDialog open title='Delete photo?' message='Confirm deletion' onYes={onYes} onNo={onNo} />,
        );
        expect(screen.getByRole('dialog')).toHaveTextContent('Confirm deletion');
        fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
        fireEvent.click(screen.getByRole('button', { name: 'OK' }));
        expect(onNo).toHaveBeenCalledOnce();
        expect(onYes).toHaveBeenCalledOnce();

        rerender(
            <ConfirmActionDialog open={false} title='Delete photo?' message='Confirm deletion'
                labelYes='Remove' labelNo='Keep' colorYes='warning' colorNo='primary'
                onYes={onYes} onNo={onNo} />,
        );
        await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument());
    });

    it('uses native text when clipboard permission is denied and copies when granted', async () => {
        const permissions = navigator.permissions.query as ReturnType<typeof vi.fn>;
        const writeText = navigator.clipboard.writeText as ReturnType<typeof vi.fn>;

        const denied = render(<Copyable value='denied text'>denied text</Copyable>);
        await waitFor(() => expect(permissions).toHaveBeenCalledWith({ name: 'clipboard-write' }));
        expect(screen.getByText('denied text')).toBeInTheDocument();
        denied.unmount();

        permissions.mockResolvedValue({ state: 'granted' });
        render(<Copyable value='copied text'><span>copy me</span></Copyable>);
        await waitFor(() => expect(screen.getByText('copy me').parentElement).toHaveClass('MuiBox-root'));
        await userEvent.click(screen.getByText('copy me'));
        await waitFor(() => expect(writeText).toHaveBeenCalledWith('copied text'));
    });

    it('loads more photos only when the page is near its bottom and removes the listener', () => {
        Object.defineProperty(window, 'innerHeight', { configurable: true, value: 600 });
        Object.defineProperty(window, 'scrollY', { configurable: true, value: 500 });
        Object.defineProperty(document.body, 'offsetHeight', { configurable: true, value: 1000 });
        const onLoadMore = vi.fn();
        const { unmount } = render(<PhotoContainer onLoadMore={onLoadMore}><div>photo item</div></PhotoContainer>);

        fireEvent.scroll(window);
        expect(onLoadMore).toHaveBeenCalledOnce();

        unmount();
        fireEvent.scroll(window);
        expect(onLoadMore).toHaveBeenCalledOnce();
    });
});
