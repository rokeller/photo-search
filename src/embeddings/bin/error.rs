use std::convert::Infallible;

use serde::Serialize;
use warp::{Rejection, Reply, http::StatusCode};

#[derive(Serialize)]
struct ErrorResponse {
    message: String,
}

pub async fn handle_rejection(err: Rejection) -> std::result::Result<impl Reply, Infallible> {
    let code;
    let message;

    if err.is_not_found() {
        code = StatusCode::NOT_FOUND;
        message = "Not Found";
    } else if let Some(body_err) = err.find::<warp::filters::body::BodyDeserializeError>() {
        eprintln!("invalid body: {}", body_err);
        code = StatusCode::BAD_REQUEST;
        message = "Invalid Body";
    } else if err.find::<warp::reject::MethodNotAllowed>().is_some() {
        code = StatusCode::METHOD_NOT_ALLOWED;
        message = "Method Not Allowed";
    } else if err.find::<crate::handler::InvalidQueryError>().is_some() {
        code = StatusCode::BAD_REQUEST;
        message = "The query must not be empty or very large.";
    } else if let Some(server_err) = err.find::<crate::handler::ServerError>() {
        code = StatusCode::INTERNAL_SERVER_ERROR;
        message = server_err.message.as_str();
    } else {
        eprintln!("unhandled error: {:?}", err);
        code = StatusCode::INTERNAL_SERVER_ERROR;
        message = "Internal Server Error";
    }

    let json = warp::reply::json(&ErrorResponse {
        message: message.into(),
    });

    Ok(warp::reply::with_status(json, code))
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::handler::{InvalidQueryError, ServerError};
    use warp::{Reply, reject};

    #[derive(Debug)]
    struct UnexpectedError;

    impl reject::Reject for UnexpectedError {}

    async fn status_for(rejection: Rejection) -> StatusCode {
        handle_rejection(rejection)
            .await
            .unwrap()
            .into_response()
            .status()
    }

    #[tokio::test]
    async fn maps_not_found_and_invalid_query_rejections() {
        assert_eq!(status_for(reject::not_found()).await, StatusCode::NOT_FOUND);
        assert_eq!(
            status_for(reject::custom(InvalidQueryError())).await,
            StatusCode::BAD_REQUEST
        );
    }

    #[tokio::test]
    async fn maps_server_and_unexpected_rejections_to_internal_error() {
        assert_eq!(
            status_for(reject::custom(ServerError {
                message: "failed".to_string()
            }))
            .await,
            StatusCode::INTERNAL_SERVER_ERROR
        );
        assert_eq!(
            status_for(reject::custom(UnexpectedError)).await,
            StatusCode::INTERNAL_SERVER_ERROR
        );
    }
}
