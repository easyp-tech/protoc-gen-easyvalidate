package tech.easyp.validate.bench;

import bench.v1.Bench;
import bench.v1.BenchValidators;
import build.buf.protovalidate.ValidationResult;
import build.buf.protovalidate.Validator;
import build.buf.protovalidate.ValidatorFactory;
import com.google.protobuf.Timestamp;
import java.time.Instant;
import java.util.concurrent.TimeUnit;
import org.openjdk.jmh.annotations.Benchmark;
import org.openjdk.jmh.annotations.BenchmarkMode;
import org.openjdk.jmh.annotations.Level;
import org.openjdk.jmh.annotations.Mode;
import org.openjdk.jmh.annotations.OutputTimeUnit;
import org.openjdk.jmh.annotations.Scope;
import org.openjdk.jmh.annotations.Setup;
import org.openjdk.jmh.annotations.State;
import org.openjdk.jmh.runner.Runner;
import org.openjdk.jmh.runner.options.Options;
import org.openjdk.jmh.runner.options.OptionsBuilder;
import org.openjdk.jmh.runner.options.TimeValue;

/**
 * JMH comparison benchmark: protoc-gen-easyvalidate (AOT Java) vs build.buf:protovalidate (Java).
 */
@BenchmarkMode(Mode.AverageTime)
@OutputTimeUnit(TimeUnit.NANOSECONDS)
@State(Scope.Benchmark)
public class ValidateBenchmarks {
    private Validator protovalidate;
    private Bench.SmallUser smallUser;
    private Bench.LargeBatch largeBatch;
    private Bench.CustomCELOrder customCelOrder;
    private Bench.NumericBulk numericBulk;

    @Setup(Level.Trial)
    public void setUp() throws Exception {
        protovalidate = ValidatorFactory.newBuilder().build();

        smallUser =
                Bench.SmallUser.newBuilder()
                        .setId("550e8400-e29b-41d4-a716-446655440000")
                        .setEmail("alice@easyp.tech")
                        .setName("Alice Developer")
                        .setAge(30)
                        .setRole(Bench.Role.ROLE_ADMIN)
                        .build();

        Bench.LargeBatch.Builder batchBuilder =
                Bench.LargeBatch.newBuilder()
                        .setBatchId("550e8400-e29b-41d4-a716-446655440000")
                        .setCustomerEmail("buyer@easyp.tech");
        for (int i = 0; i < 1000; i++) {
            batchBuilder.addItems(
                    Bench.OrderItem.newBuilder()
                            .setItemId("550e8400-e29b-41d4-a716-446655440000")
                            .setSku("SKU-1024")
                            .setPriceCents(1999L)
                            .setQuantity(2)
                            .addTags("fast")
                            .addTags("prio")
                            .addTags("sale")
                            .build());
        }
        largeBatch = batchBuilder.build();

        Instant now = Instant.parse("2026-12-18T12:00:00Z");
        Bench.CustomCELOrder.Builder celBuilder =
                Bench.CustomCELOrder.newBuilder()
                        .setCreatedAt(Timestamp.newBuilder().setSeconds(now.getEpochSecond()).build())
                        .setDeliverBy(
                                Timestamp.newBuilder().setSeconds(now.plusSeconds(7200).getEpochSecond()).build())
                        .setSubtotalCents(50_000L)
                        .setDiscountCents(5_000L);
        for (int i = 0; i < 32; i++) {
            celBuilder.addScores(i + 1);
        }
        customCelOrder = celBuilder.build();

        Bench.NumericBulk.Builder bulkBuilder = Bench.NumericBulk.newBuilder();
        for (int i = 0; i < 10_000; i++) {
            bulkBuilder.addValues(i * 0.25);
        }
        numericBulk = bulkBuilder.build();

        // Sanity-verify all 4 payloads pass both validators before benchmarking.
        BenchValidators.validate(smallUser);
        BenchValidators.validate(largeBatch);
        BenchValidators.validate(customCelOrder);
        BenchValidators.validate(numericBulk);
        verifyProtovalidate(smallUser);
        verifyProtovalidate(largeBatch);
        verifyProtovalidate(customCelOrder);
        verifyProtovalidate(numericBulk);
    }

    private void verifyProtovalidate(com.google.protobuf.Message msg) throws Exception {
        ValidationResult res = protovalidate.validate(msg);
        if (!res.isSuccess()) {
            throw new IllegalStateException("protovalidate rejected valid benchmark fixture: " + res);
        }
    }

    @Benchmark
    public void smallUser_easyValidate() {
        BenchValidators.validate(smallUser);
    }

    @Benchmark
    public boolean smallUser_protovalidate() throws Exception {
        return protovalidate.validate(smallUser).isSuccess();
    }

    @Benchmark
    public void largeBatch1000_easyValidate() {
        BenchValidators.validate(largeBatch);
    }

    @Benchmark
    public boolean largeBatch1000_protovalidate() throws Exception {
        return protovalidate.validate(largeBatch).isSuccess();
    }

    @Benchmark
    public void customCel_easyValidate() {
        BenchValidators.validate(customCelOrder);
    }

    @Benchmark
    public boolean customCel_protovalidate() throws Exception {
        return protovalidate.validate(customCelOrder).isSuccess();
    }

    @Benchmark
    public void numericBulk10000_easyValidate() {
        BenchValidators.validate(numericBulk);
    }

    @Benchmark
    public boolean numericBulk10000_protovalidate() throws Exception {
        return protovalidate.validate(numericBulk).isSuccess();
    }

    public static void main(String[] args) throws Exception {
        Options opts =
                new OptionsBuilder()
                        .include(ValidateBenchmarks.class.getSimpleName())
                        .warmupIterations(3)
                        .warmupTime(TimeValue.seconds(1))
                        .measurementIterations(5)
                        .measurementTime(TimeValue.seconds(1))
                        .forks(1)
                        .build();
        new Runner(opts).run();
    }
}
