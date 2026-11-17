package mongodb

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// MongoDal defines generic data access operations for a typed MongoDB collection.
// Conforms to the microservice DAL contract used across banking services.
type MongoDal[T any] interface {
	FindOne(ctx context.Context, filter, projection bson.M) (*T, error)
	Find(ctx context.Context, filter, projection bson.M) ([]*T, error)
	InsertOne(ctx context.Context, document *T) error
	UpdateOne(ctx context.Context, filter bson.M, update any) error
	DeleteOne(ctx context.Context, filter bson.M) error
	CountDocuments(ctx context.Context, filter bson.M) (int64, error)
	Collection() *mongo.Collection
}

type mongoDalImpl[T any] struct {
	collection *mongo.Collection
}

// NewMongoDal creates a new MongoDal instance for type T on client.Database(dbName).Collection(collName).
func NewMongoDal[T any](client *mongo.Client, dbName, collName string) MongoDal[T] {
	return &mongoDalImpl[T]{
		collection: client.Database(dbName).Collection(collName),
	}
}

// NewMongoDalFromDB creates a new MongoDal instance directly from a Database.
func NewMongoDalFromDB[T any](db *mongo.Database, collName string) MongoDal[T] {
	return &mongoDalImpl[T]{
		collection: db.Collection(collName),
	}
}

func (m *mongoDalImpl[T]) FindOne(ctx context.Context, filter, projection bson.M) (*T, error) {
	opts := options.FindOne()
	if projection != nil {
		opts.SetProjection(projection)
	}
	var result T
	err := m.collection.FindOne(ctx, filter, opts).Decode(&result)
	if err != nil {
		return nil, err
	}
	return &result, nil
}

func (m *mongoDalImpl[T]) Find(ctx context.Context, filter, projection bson.M) ([]*T, error) {
	opts := options.Find()
	if projection != nil {
		opts.SetProjection(projection)
	}
	cursor, err := m.collection.Find(ctx, filter, opts)
	if err != nil {
		return nil, err
	}
	defer cursor.Close(ctx)

	var results []*T
	if err := cursor.All(ctx, &results); err != nil {
		return nil, err
	}
	return results, nil
}

func (m *mongoDalImpl[T]) InsertOne(ctx context.Context, document *T) error {
	_, err := m.collection.InsertOne(ctx, document)
	return err
}

func (m *mongoDalImpl[T]) UpdateOne(ctx context.Context, filter bson.M, update any) error {
	_, err := m.collection.UpdateOne(ctx, filter, update)
	return err
}

func (m *mongoDalImpl[T]) DeleteOne(ctx context.Context, filter bson.M) error {
	_, err := m.collection.DeleteOne(ctx, filter)
	return err
}

func (m *mongoDalImpl[T]) CountDocuments(ctx context.Context, filter bson.M) (int64, error) {
	return m.collection.CountDocuments(ctx, filter)
}

func (m *mongoDalImpl[T]) Collection() *mongo.Collection {
	return m.collection
}
