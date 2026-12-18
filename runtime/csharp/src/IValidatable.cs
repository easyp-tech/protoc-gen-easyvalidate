namespace EasyP.Validate.Runtime
{
    /// <summary>
    /// Implemented by protobuf message classes augmented by protoc-gen-easyvalidate partial classes.
    /// </summary>
    public interface IValidatable
    {
        /// <summary>Validates this message and stops at the first constraint violation (fail-fast).</summary>
        void Validate();

        /// <summary>Validates this message and collects all constraint violations.</summary>
        void ValidateAll();

        /// <summary>Validates this message using custom runtime validation options.</summary>
        void ValidateWithOptions(ValidateOptions? options);

        /// <summary>
        /// Appends constraint violations on this message into a shared low-allocation <see cref="ValidationState"/>.
        /// Used for nested message traversal across packages and assemblies.
        /// </summary>
        void ValidateWithState(ValidationState state);
    }
}
