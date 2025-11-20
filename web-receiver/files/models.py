import os
from django.db import models
from django.contrib.auth.models import User


def user_directory_path(instance, filename):
    # file will be uploaded to MEDIA_ROOT/users/<username>/uploads/<filename>
    return 'users/{0}/uploads/{1}'.format(instance.owner.username, filename)


class File(models.Model):
    owner = models.ForeignKey(User, on_delete=models.CASCADE)
    original_name = models.CharField(max_length=255)
    file = models.FileField(upload_to=user_directory_path)
    size = models.BigIntegerField(editable=False)
    hash = models.CharField(max_length=64, blank=True, null=True)
    uploaded_at = models.DateTimeField(auto_now_add=True)

    def save(self, *args, **kwargs):
        if not self.id and self.file:
            self.size = self.file.size
            self.original_name = self.file.name
        super().save(*args, **kwargs)

    def __str__(self):
        return self.original_name


class ReceivedFile(models.Model):
    owner = models.ForeignKey(User, on_delete=models.CASCADE, related_name='received_files')
    from_username = models.CharField(max_length=150)
    original_name = models.CharField(max_length=255)
    storage_path = models.CharField(max_length=500)
    size = models.BigIntegerField(blank=True, null=True)
    hash = models.CharField(max_length=64, blank=True, null=True)
    received_at = models.DateTimeField(auto_now_add=True)
    transfer_id = models.CharField(max_length=255, blank=True, null=True)

    def __str__(self):
        return f"{self.original_name} from {self.from_username}"
