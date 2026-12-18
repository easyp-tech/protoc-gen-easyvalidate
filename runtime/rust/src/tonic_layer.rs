use crate::error::{Validatable, ValidationError};
use crate::options::ValidateOptions;

/// Converts a [`ValidationError`] into a [`tonic::Status`] (`InvalidArgument` for
/// schema violations, `Internal` for runtime evaluation errors).
pub fn validation_error_to_status(err: &ValidationError) -> tonic::Status {
    if err.is_runtime_error() {
        tonic::Status::internal(err.to_string())
    } else {
        tonic::Status::invalid_argument(err.to_string())
    }
}

impl From<ValidationError> for tonic::Status {
    fn from(err: ValidationError) -> Self {
        validation_error_to_status(&err)
    }
}

/// Validates an incoming [`tonic::Request`] payload using fail-fast validation.
#[inline]
pub fn validate_request<T: Validatable>(
    req: tonic::Request<T>,
) -> Result<tonic::Request<T>, tonic::Status> {
    req.get_ref().validate()?;
    Ok(req)
}

/// Validates an incoming [`tonic::Request`] payload using collect-all validation.
#[inline]
pub fn validate_request_all<T: Validatable>(
    req: tonic::Request<T>,
) -> Result<tonic::Request<T>, tonic::Status> {
    req.get_ref().validate_all()?;
    Ok(req)
}

/// Validates an incoming [`tonic::Request`] payload with explicit [`ValidateOptions`].
#[inline]
pub fn validate_request_with_options<T: Validatable>(
    req: tonic::Request<T>,
    opts: &ValidateOptions,
) -> Result<tonic::Request<T>, tonic::Status> {
    req.get_ref().validate_with_options(opts)?;
    Ok(req)
}
