//go:build integration

package kafkatest

import (
	"context"
	"errors"
	"testing"
	"time"

	kafkago "github.com/segmentio/kafka-go"
)

// EnsureTopic creates the one-partition topic when it does not exist yet and waits for its leader;
// asking for a topic that exists is not an error. Tests of the service itself use it for the topic the
// service names (the broker has topic auto-creation off).
func EnsureTopic(t *testing.T, topic string) {
	t.Helper()
	conn, err := kafkago.Dial("tcp", Brokers(t)[0])
	if err != nil {
		t.Fatalf("dial broker: %v", err)
	}
	defer func() { _ = conn.Close() }()
	if parts, err := conn.ReadPartitions(topic); err == nil && len(parts) > 0 {
		return
	}
	if err := conn.CreateTopics(kafkago.TopicConfig{Topic: topic, NumPartitions: 1, ReplicationFactor: 1}); err != nil && !errors.Is(err, kafkago.TopicAlreadyExists) {
		t.Fatalf("create topic %s: %v", topic, err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if parts, err := conn.ReadPartitions(topic); err == nil && len(parts) == 1 && parts[0].Leader.ID != 0 {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("topic %s never got a leader", topic)
}

// ReadFrom reads exactly n messages from the single partition of topic, starting at offset, and fails
// the test if they do not arrive within timeout. A test takes the offset (EndOffset) before its
// stimulus, so it reads only what the stimulus caused.
func ReadFrom(t *testing.T, topic string, offset int64, n int, timeout time.Duration) []Message {
	t.Helper()
	Brokers(t)
	out, err := TryReadFrom(topic, offset, n, timeout)
	if err != nil {
		t.Fatalf("read %d messages from %s at %d: %v (got %d)", n, topic, offset, err, len(out))
	}
	return out
}

// TryReadFrom is ReadFrom that returns what it read and the error instead of failing the test.
func TryReadFrom(topic string, offset int64, n int, timeout time.Duration) ([]Message, error) {
	reader := kafkago.NewReader(kafkago.ReaderConfig{Brokers: brokers, Topic: topic, Partition: 0, MinBytes: 1, MaxBytes: 1 << 20})
	defer func() { _ = reader.Close() }()
	if err := reader.SetOffset(offset); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out := make([]Message, 0, n)
	for len(out) < n {
		m, err := reader.ReadMessage(ctx)
		if err != nil {
			return out, err
		}
		headers := make(map[string]string, len(m.Headers))
		for _, h := range m.Headers {
			headers[h.Key] = string(h.Value)
		}
		out = append(out, Message{Key: string(m.Key), Value: m.Value, Headers: headers})
	}
	return out, nil
}

// Placed is a message with where the broker put it.
type Placed struct {
	Message
	Partition int
	Offset    int64
}

// ReadAll reads every message of every partition of topic, from the start to the end offset the
// partition had when the call began.
func ReadAll(t *testing.T, topic string, partitions int, timeout time.Duration) []Placed {
	t.Helper()
	var out []Placed
	for p := 0; p < partitions; p++ {
		conn, err := kafkago.DialLeader(context.Background(), "tcp", Brokers(t)[0], topic, p)
		if err != nil {
			t.Fatalf("dial the leader of %s/%d: %v", topic, p, err)
		}
		end, err := conn.ReadLastOffset()
		_ = conn.Close()
		if err != nil {
			t.Fatalf("end offset of %s/%d: %v", topic, p, err)
		}
		reader := kafkago.NewReader(kafkago.ReaderConfig{Brokers: Brokers(t), Topic: topic, Partition: p, MinBytes: 1, MaxBytes: 10 << 20})
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		for off := int64(0); off < end; off++ {
			m, err := reader.ReadMessage(ctx)
			if err != nil {
				t.Fatalf("read %s/%d offset %d: %v", topic, p, off, err)
			}
			headers := make(map[string]string, len(m.Headers))
			for _, h := range m.Headers {
				headers[h.Key] = string(h.Value)
			}
			out = append(out, Placed{Message: Message{Key: string(m.Key), Value: m.Value, Headers: headers}, Partition: p, Offset: m.Offset})
		}
		cancel()
		_ = reader.Close()
	}
	return out
}
