using System;

namespace EasyP.Validate.Runtime
{
    /// <summary>
    /// Exception thrown when validation encounters a runtime evaluation error
    /// (for example invalid UTF-8 in <c>bytes.pattern</c>, division by zero, or out-of-bounds indexing in CEL).
    /// </summary>
    public sealed class ValidationRuntimeException : Exception
    {
        public ValidationRuntimeException(string message)
            : base(message)
        {
        }

        public ValidationRuntimeException(string message, Exception innerException)
            : base(message, innerException)
        {
        }
    }
}
